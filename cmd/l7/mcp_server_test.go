package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/orchestrationconfig"
)

func TestMCPNegotiatesVersionAndListsVersionedTools(t *testing.T) {
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"missing","params":{}}`,
	}, "\n") + "\n"
	var output, diagnostic bytes.Buffer
	if code := serveMCP(context.Background(), t.TempDir(), strings.NewReader(input), &output, &diagnostic); code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("code=%d output=%s diagnostic=%s", code, output.String(), diagnostic.String())
	}
	responses := decodeMCPResponses(t, output.Bytes())
	if len(responses) != 3 {
		t.Fatalf("responses=%#v", responses)
	}
	initialize, _ := responses[0].Result.(map[string]any)
	if initialize["protocolVersion"] != "2025-11-25" {
		t.Fatalf("initialize=%#v", initialize)
	}
	listed, _ := responses[1].Result.(map[string]any)
	tools, _ := listed["tools"].([]any)
	if len(tools) != 6 {
		t.Fatalf("tools=%#v", tools)
	}
	for _, raw := range tools {
		tool, _ := raw.(map[string]any)
		if !strings.HasPrefix(tool["name"].(string), "l7_v1_") {
			t.Fatalf("unversioned tool: %#v", tool)
		}
		annotations, ok := tool["annotations"].(map[string]any)
		if !ok {
			t.Fatalf("missing MCP 2025-11-25 annotations on %s", tool["name"])
		}
		for _, hint := range []string{"readOnlyHint", "destructiveHint", "idempotentHint", "openWorldHint"} {
			if _, ok := annotations[hint].(bool); !ok {
				t.Fatalf("missing boolean annotation %s on %s", hint, tool["name"])
			}
		}
		outputSchema, ok := tool["outputSchema"].(map[string]any)
		if !ok || outputSchema["type"] != "object" {
			t.Fatalf("missing MCP 2025-11-25 outputSchema on %s: %#v", tool["name"], tool["outputSchema"])
		}
	}
	if responses[2].Error == nil || responses[2].Error.Code != -32601 {
		t.Fatalf("unknown method response=%#v", responses[2])
	}
}

func TestMCPToolCallReturnsStructuredAndTextEnvelope(t *testing.T) {
	repository := cliRepository(t)
	configuration := orchestrationconfig.AppliedDefault()
	configuration.Providers = []orchestrationconfig.Provider{}
	data, err := json.Marshal(configuration)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repository, ".l7"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repository, ".l7", "orchestration.json"), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	input := `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"l7_v1_onboard","arguments":{"action":"status"}}}` + "\n"
	var output bytes.Buffer
	if code := serveMCP(context.Background(), repository, strings.NewReader(input), &output, &bytes.Buffer{}); code != 0 {
		t.Fatalf("code=%d output=%s", code, output.String())
	}
	responses := decodeMCPResponses(t, output.Bytes())
	result, _ := responses[0].Result.(map[string]any)
	content, _ := result["content"].([]any)
	structured, _ := result["structuredContent"].(map[string]any)
	if len(content) != 1 || structured["command"] != "onboard" || result["isError"] != false {
		t.Fatalf("tool result=%#v", result)
	}
	text, _ := content[0].(map[string]any)
	if !strings.Contains(text["text"].(string), `"next"`) {
		t.Fatalf("text fallback=%#v", text)
	}
}

func TestMCPCrewToolMapsToExactCLIArguments(t *testing.T) {
	cases := []struct {
		values map[string]any
		want   string
	}{
		{map[string]any{"action": "status"}, "status"},
		{map[string]any{"action": "plan", "objective": "crew.md", "target": "l7/crew", "commands": []any{[]any{"go", "test", "./..."}}}, `plan|--objective|crew.md|--target|l7/crew|--command-json|["go","test","./..."]`},
		{map[string]any{"action": "start", "plan": "crew-0123456789ab", "digest": "sha256:x", "owner": "Anup", "role": "owner", "confirm": true}, "start|--plan|crew-0123456789ab|--digest|sha256:x|--owner|Anup|--role|owner|--confirm"},
		{map[string]any{"action": "wait", "since": "1.2", "timeout": float64(30)}, "wait|--since|1.2|--timeout|30"},
		{map[string]any{"action": "answer", "decision": "crew-0123456789ab-t01-d01", "choice": "retry"}, "answer|--decision|crew-0123456789ab-t01-d01|--choice|retry"},
		{map[string]any{"action": "attach", "task": "crew-0123456789ab-t01"}, "attach|--task|crew-0123456789ab-t01"},
		{map[string]any{"action": "release", "task": "crew-0123456789ab-t01"}, "release|--task|crew-0123456789ab-t01"},
		{map[string]any{"action": "plan", "objective": "crew.md", "deliver": "pr"}, "plan|--objective|crew.md|--deliver|pr"},
		{map[string]any{"action": "merge", "task": "crew-0123456789ab-t01", "head": strings.Repeat("c", 40), "confirm": true}, "merge|--task|crew-0123456789ab-t01|--head|" + strings.Repeat("c", 40) + "|--confirm"},
		{map[string]any{"action": "merge", "task": "crew-0123456789ab-t01", "head": strings.Repeat("c", 40)}, "merge|--task|crew-0123456789ab-t01|--head|" + strings.Repeat("c", 40)},
	}
	for _, test := range cases {
		command, arguments, err := mcpToolArguments("l7_v1_crew", test.values)
		if err != nil || command != "crew" || strings.Join(arguments, "|") != test.want {
			t.Fatalf("values=%v command=%q arguments=%q err=%v", test.values, command, arguments, err)
		}
	}
	for _, values := range []map[string]any{{"action": "supervise"}, {"action": "watch"}, {"action": "view"}, {"action": "deploy"}, {"action": "status", "push": true}} {
		if _, _, err := mcpToolArguments("l7_v1_crew", values); err == nil {
			t.Fatalf("crew tool accepted %v", values)
		}
	}
}

func TestMCPRejectsUnknownToolArguments(t *testing.T) {
	_, _, err := mcpToolArguments("l7_v1_onboard", map[string]any{"action": "status", "secret": "value"})
	if err == nil || !strings.Contains(err.Error(), "unknown tool argument") {
		t.Fatalf("error=%v", err)
	}
}

func TestMCPRouteExplainForwardsExplicitFalseFlags(t *testing.T) {
	command, arguments, err := mcpToolArguments("l7_v1_route_explain", map[string]any{
		"task":  "analyze-only",
		"tools": false,
		"edit":  false,
	})
	if err != nil || command != "route" {
		t.Fatalf("command=%q arguments=%v err=%v", command, arguments, err)
	}
	joined := strings.Join(arguments, "|")
	if !strings.Contains(joined, "--no-tools") || !strings.Contains(joined, "--no-edit") {
		t.Fatalf("expected --no-tools and --no-edit in %q", joined)
	}
	// Verify routeCommand accepts --no-tools, --no-edit, and repeatable --language/--work-kind.
	repository := cliRepository(t)
	_, err = executeOrchestration(context.Background(), "route", []string{
		"explain", "--task", "t1", "--no-tools", "--no-edit",
		"--language", "go", "--language", "typescript",
		"--work-kind", "security", "--work-kind", "architecture",
	}, repository)
	if err == nil || !strings.Contains(err.Error(), "verified provider snapshot is unavailable") {
		t.Fatalf("expected flags to parse cleanly up to snapshot lookup, got err=%v", err)
	}
	if _, err := executeOrchestration(context.Background(), "route", []string{
		"explain", "--task", "t1", "--tools", "--no-tools",
	}, repository); err == nil || !strings.Contains(err.Error(), "conflicting") {
		t.Fatalf("expected conflicting --tools/--no-tools error, got %v", err)
	}
}

func TestMCPHandlesConcurrentToolCallsAndCancellation(t *testing.T) {
	previous := mcpExecute
	defer func() { mcpExecute = previous }()

	slowStarted := make(chan struct{})
	slowCancelled := make(chan struct{})
	fastDone := make(chan struct{})

	mcpExecute = func(ctx context.Context, command string, arguments []string, cwd string) (orchestrationEnvelope, error) {
		if command == "crew" && len(arguments) > 0 && arguments[0] == "wait" {
			close(slowStarted)
			<-ctx.Done()
			close(slowCancelled)
			return orchestrationEnvelope{}, ctx.Err()
		}
		if command == "onboard" {
			defer close(fastDone)
			return passEnvelope("onboard", "L7-TEST-000", "ok", "fast completed", "done", nil), nil
		}
		return passEnvelope(command, "L7-TEST-000", "ok", "ok", "done", nil), nil
	}

	inReader, inWriter := io.Pipe()
	outReader, outWriter := io.Pipe()
	var diagnostic bytes.Buffer
	exitCode := make(chan int, 1)
	rawOutCh := make(chan []byte, 1)
	go func() {
		data, _ := io.ReadAll(outReader)
		rawOutCh <- data
	}()
	go func() {
		exitCode <- serveMCP(context.Background(), t.TempDir(), inReader, outWriter, &diagnostic)
		_ = outWriter.Close()
	}()

	// 1. Start a blocking call (id 10).
	_, _ = io.WriteString(inWriter, `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"l7_v1_crew","arguments":{"action":"wait","timeout":30}}}`+"\n")
	select {
	case <-slowStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("blocking tool call did not start")
	}

	// 2. Send a fast call (id 11) while id 10 is still blocked; it must complete concurrently.
	_, _ = io.WriteString(inWriter, `{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"l7_v1_onboard","arguments":{"action":"status"}}}`+"\n")
	select {
	case <-fastDone:
	case <-time.After(3 * time.Second):
		t.Fatal("concurrent tool call was head-of-line blocked by slow call")
	}

	// 3. Cancel id 10 via notifications/cancelled; it must abort and suppress its response.
	_, _ = io.WriteString(inWriter, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":10,"reason":"test cancel"}}`+"\n")
	select {
	case <-slowCancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("notifications/cancelled did not cancel in-flight tool call")
	}

	_ = inWriter.Close()
	rawOut := <-rawOutCh
	if code := <-exitCode; code != 0 || diagnostic.Len() != 0 {
		t.Fatalf("serveMCP code=%d diagnostic=%q", code, diagnostic.String())
	}
	responses := decodeMCPResponses(t, rawOut)
	if len(responses) != 1 || string(responses[0].ID) != "11" {
		t.Fatalf("expected only response id 11 (id 10 cancelled), got %#v", responses)
	}
}

func decodeMCPResponses(t *testing.T, data []byte) []mcpResponse {
	t.Helper()
	responses := []mcpResponse{}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		var response mcpResponse
		if err := json.Unmarshal(scanner.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		responses = append(responses, response)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return responses
}
