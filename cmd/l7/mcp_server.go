package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/addressanup/level7-dev-loop/internal/l7/domain"
)

const (
	mcpProtocolVersion    = "2025-11-25"
	maxConcurrentMCPCalls = 16
)

// mcpExecute invokes one orchestration command for an MCP tools/call; tests
// replace it to exercise concurrent execution and cancellation deterministically.
var mcpExecute = executeOrchestration

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpError       `json:"error,omitempty"`
}

type mcpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpToolAnnotations struct {
	ReadOnlyHint    bool `json:"readOnlyHint"`
	DestructiveHint bool `json:"destructiveHint"`
	IdempotentHint  bool `json:"idempotentHint"`
	OpenWorldHint   bool `json:"openWorldHint"`
}

type mcpTool struct {
	Name         string              `json:"name"`
	Description  string              `json:"description"`
	InputSchema  map[string]any      `json:"inputSchema"`
	OutputSchema map[string]any      `json:"outputSchema,omitempty"`
	Annotations  *mcpToolAnnotations `json:"annotations,omitempty"`
}

type mcpInFlight struct {
	cancel    context.CancelFunc
	cancelled atomic.Bool
}

func serveMCP(ctx context.Context, cwd string, input io.Reader, output, diagnostic io.Writer) int {
	serverCtx, serverCancel := context.WithCancel(ctx)
	defer serverCancel()

	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 64<<10), 16<<20)
	encoder := json.NewEncoder(output)

	var (
		writeMu      sync.Mutex
		writeErrOnce sync.Once
		writeFailed  atomic.Bool
		inFlightMu   sync.Mutex
		inFlight     = map[string]*mcpInFlight{}
		sem          = make(chan struct{}, maxConcurrentMCPCalls)
		wg           sync.WaitGroup
	)

	writeResponse := func(response mcpResponse) bool {
		writeMu.Lock()
		err := encoder.Encode(response)
		writeMu.Unlock()
		if err != nil {
			writeFailed.Store(true)
			writeErrOnce.Do(func() { fmt.Fprintln(diagnostic, "L7 MCP output failed") })
			serverCancel()
			return false
		}
		return true
	}

	cancelInFlight := func(rawID json.RawMessage) {
		key := canonicalMCPID(rawID)
		if key == "" {
			return
		}
		inFlightMu.Lock()
		entry := inFlight[key]
		inFlightMu.Unlock()
		if entry != nil {
			entry.cancelled.Store(true)
			entry.cancel()
		}
	}

	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			serverCancel()
			wg.Wait()
			return 130
		}
		if writeFailed.Load() {
			wg.Wait()
			return 1
		}
		line := scanner.Bytes()
		if len(strings.TrimSpace(string(line))) == 0 {
			continue
		}
		var request mcpRequest
		if err := json.Unmarshal(line, &request); err != nil || request.JSONRPC != "2.0" || request.Method == "" {
			if !writeResponse(mcpResponse{JSONRPC: "2.0", Error: &mcpError{Code: -32700, Message: "invalid JSON-RPC request"}}) {
				wg.Wait()
				return 1
			}
			continue
		}
		idKey := canonicalMCPID(request.ID)
		if idKey == "" || idKey == "null" {
			if request.Method == "notifications/cancelled" {
				var notice struct {
					RequestID json.RawMessage `json:"requestId"`
				}
				if json.Unmarshal(request.Params, &notice) == nil {
					cancelInFlight(notice.RequestID)
				}
			}
			continue
		}
		if request.Method != "tools/call" {
			response := handleMCP(serverCtx, cwd, request)
			if !writeResponse(response) {
				wg.Wait()
				return 1
			}
			continue
		}
		var call struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if json.Unmarshal(request.Params, &call) != nil || call.Name == "" {
			if !writeResponse(mcpResponse{JSONRPC: "2.0", ID: request.ID, Error: &mcpError{Code: -32602, Message: "invalid tool call"}}) {
				wg.Wait()
				return 1
			}
			continue
		}
		command, arguments, err := mcpToolArguments(call.Name, call.Arguments)
		if err != nil {
			if !writeResponse(mcpResponse{JSONRPC: "2.0", ID: request.ID, Error: &mcpError{Code: -32602, Message: err.Error()}}) {
				wg.Wait()
				return 1
			}
			continue
		}
		callCtx, callCancel := context.WithCancel(serverCtx)
		entry := &mcpInFlight{cancel: callCancel}
		inFlightMu.Lock()
		if _, exists := inFlight[idKey]; exists {
			inFlightMu.Unlock()
			callCancel()
			if !writeResponse(mcpResponse{JSONRPC: "2.0", ID: request.ID, Error: &mcpError{Code: -32600, Message: "duplicate in-flight request id"}}) {
				wg.Wait()
				return 1
			}
			continue
		}
		inFlight[idKey] = entry
		inFlightMu.Unlock()

		select {
		case sem <- struct{}{}:
		case <-serverCtx.Done():
			callCancel()
			inFlightMu.Lock()
			delete(inFlight, idKey)
			inFlightMu.Unlock()
			wg.Wait()
			if ctx.Err() != nil {
				return 130
			}
			return 1
		}

		reqID := append(json.RawMessage(nil), request.ID...)
		wg.Add(1)
		go func(reqID json.RawMessage, key, command string, arguments []string, callCtx context.Context, entry *mcpInFlight) {
			defer func() {
				entry.cancel()
				inFlightMu.Lock()
				delete(inFlight, key)
				inFlightMu.Unlock()
				<-sem
				wg.Done()
			}()
			envelope, executeErr := mcpExecute(callCtx, command, arguments, cwd)
			if entry.cancelled.Load() {
				return
			}
			if executeErr != nil {
				envelope = failedEnvelope(command, "L7-MCP-002", "failed", executeErr.Error(), nextForFailure(command))
			}
			text, _ := json.Marshal(envelope)
			writeResponse(mcpResponse{
				JSONRPC: "2.0",
				ID:      reqID,
				Result: map[string]any{
					"content":           []any{map[string]any{"type": "text", "text": string(text)}},
					"structuredContent": envelope,
					"isError":           envelope.Outcome != "PASS",
				},
			})
		}(reqID, idKey, command, arguments, callCtx, entry)
	}
	if ctx.Err() != nil {
		serverCancel()
		wg.Wait()
		return 130
	}
	wg.Wait()
	if writeFailed.Load() {
		return 1
	}
	if err := scanner.Err(); err != nil {
		fmt.Fprintln(diagnostic, "L7 MCP input exceeded framing bounds")
		return 1
	}
	return 0
}

func canonicalMCPID(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	var compact bytes.Buffer
	if json.Compact(&compact, trimmed) != nil {
		return string(trimmed)
	}
	return compact.String()
}

func handleMCP(ctx context.Context, cwd string, request mcpRequest) mcpResponse {
	response := mcpResponse{JSONRPC: "2.0", ID: request.ID}
	switch request.Method {
	case "initialize":
		protocol := mcpProtocolVersion
		var initialize struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if json.Unmarshal(request.Params, &initialize) == nil && supportedMCPVersion(initialize.ProtocolVersion) {
			protocol = initialize.ProtocolVersion
		}
		response.Result = map[string]any{
			"protocolVersion": protocol,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "level7", "version": version},
			"instructions":    "Level 7 v1 tools are local-first, policy-bound, and stop before deployment.",
		}
	case "ping":
		response.Result = map[string]any{}
	case "tools/list":
		response.Result = map[string]any{"tools": mcpTools()}
	case "tools/call":
		var call struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if json.Unmarshal(request.Params, &call) != nil || call.Name == "" {
			response.Error = &mcpError{Code: -32602, Message: "invalid tool call"}
			return response
		}
		command, arguments, err := mcpToolArguments(call.Name, call.Arguments)
		if err != nil {
			response.Error = &mcpError{Code: -32602, Message: err.Error()}
			return response
		}
		envelope, executeErr := mcpExecute(ctx, command, arguments, cwd)
		if executeErr != nil {
			envelope = failedEnvelope(command, "L7-MCP-002", "failed", executeErr.Error(), nextForFailure(command))
		}
		text, _ := json.Marshal(envelope)
		response.Result = map[string]any{
			"content":           []any{map[string]any{"type": "text", "text": string(text)}},
			"structuredContent": envelope,
			"isError":           envelope.Outcome != "PASS",
		}
	default:
		response.Error = &mcpError{Code: -32601, Message: "method not found"}
	}
	return response
}

func supportedMCPVersion(value string) bool {
	switch value {
	case "2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25":
		return true
	default:
		return false
	}
}

func mcpEnvelopeOutputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"schema":  map[string]any{"type": "integer"},
			"outcome": map[string]any{"type": "string"},
			"code":    map[string]any{"type": "string"},
			"command": map[string]any{"type": "string"},
			"state":   map[string]any{"type": "string"},
			"version": map[string]any{"type": "string"},
			"message": map[string]any{"type": "string"},
			"next":    map[string]any{"type": "string"},
			"data":    map[string]any{},
		},
		"required": []string{"schema", "outcome", "code", "command", "state", "version", "message", "next"},
	}
}

func mcpTools() []mcpTool {
	object := func(properties map[string]any, required ...string) map[string]any {
		value := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
		if len(required) > 0 {
			value["required"] = required
		}
		return value
	}
	enum := func(values ...string) map[string]any { return map[string]any{"type": "string", "enum": values} }
	text := func() map[string]any { return map[string]any{"type": "string", "minLength": 1, "maxLength": 4096} }
	return []mcpTool{
		{
			Name:         "l7_v1_onboard",
			Description:  "Inspect project state or explicitly apply the default-off orchestration policy.",
			InputSchema:  object(map[string]any{"action": enum("status", "apply")}, "action"),
			OutputSchema: mcpEnvelopeOutputSchema(),
			Annotations:  &mcpToolAnnotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: true, OpenWorldHint: false},
		},
		{
			Name:         "l7_v1_provider_discovery",
			Description:  "List local capabilities without gateway traffic or explicitly probe configured providers.",
			InputSchema:  object(map[string]any{"action": enum("list", "probe")}, "action"),
			OutputSchema: mcpEnvelopeOutputSchema(),
			Annotations:  &mcpToolAnnotations{ReadOnlyHint: true, DestructiveHint: false, IdempotentHint: true, OpenWorldHint: true},
		},
		{
			Name:         "l7_v1_route_explain",
			Description:  "Persist and explain capability filtering and balanced model/effort routing.",
			InputSchema:  object(map[string]any{"task": text(), "complexity": enum("C1", "C2", "C3", "C4"), "risk": map[string]any{"type": "integer", "minimum": 1, "maximum": 3}, "context": map[string]any{"type": "integer", "minimum": 0}, "tools": map[string]any{"type": "boolean"}, "edit": map[string]any{"type": "boolean"}, "resume": map[string]any{"type": "boolean"}, "review": map[string]any{"type": "boolean"}, "language": text(), "work_kind": enum("security", "architecture", "release", "implementation", "review"), "prior_failures": map[string]any{"type": "integer", "minimum": 0}, "implementer_provider": text(), "implementer_model": text()}, "task"),
			OutputSchema: mcpEnvelopeOutputSchema(),
			Annotations:  &mcpToolAnnotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: true, OpenWorldHint: false},
		},
		{
			Name:         "l7_v1_memory",
			Description:  "Incrementally synchronize, rebuild, or query private Git-bound codebase memory.",
			InputSchema:  object(map[string]any{"action": enum("incremental", "rebuild", "query"), "query": text()}, "action"),
			OutputSchema: mcpEnvelopeOutputSchema(),
			Annotations:  &mcpToolAnnotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: true, OpenWorldHint: false},
		},
		{
			Name:         "l7_v1_cyber",
			Description:  "Run read-only Cyber audit, explicitly isolated active confirmation, or produce a separate remediation brief.",
			InputSchema:  object(map[string]any{"action": enum("audit", "remediate"), "active": map[string]any{"type": "boolean"}, "export": enum("markdown", "json"), "report": text()}, "action"),
			OutputSchema: mcpEnvelopeOutputSchema(),
			Annotations:  &mcpToolAnnotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: true, OpenWorldHint: false},
		},
		{
			Name:         "l7_v1_crew",
			Description:  "Plan, approve, supervise, and steer parallel crew tasks that merge into a local branch or, with deliver pr, open pull requests; attach hands one task to its owner, release returns it, and merge merges one pull request at an exact head.",
			InputSchema:  object(map[string]any{"action": enum("plan", "start", "status", "wait", "decisions", "answer", "attach", "release", "merge", "resume", "cancel"), "objective": text(), "target": text(), "deliver": enum(domain.CrewDeliveryLocal, domain.CrewDeliveryPR), "head": text(), "commands": map[string]any{"type": "array", "items": map[string]any{"type": "array", "items": text(), "maxItems": 64}, "maxItems": 64}, "plan": text(), "digest": text(), "owner": text(), "role": text(), "confirm": map[string]any{"type": "boolean"}, "since": text(), "timeout": map[string]any{"type": "integer", "minimum": 0, "maximum": 3600}, "decision": text(), "choice": enum(domain.CrewAnswerRetry, domain.CrewAnswerRestart, domain.CrewAnswerCancel), "task": text()}, "action"),
			OutputSchema: mcpEnvelopeOutputSchema(),
			Annotations:  &mcpToolAnnotations{ReadOnlyHint: false, DestructiveHint: true, IdempotentHint: false, OpenWorldHint: true},
		},
	}
}

func mcpToolArguments(name string, values map[string]any) (string, []string, error) {
	allowed := func(keys ...string) error {
		set := map[string]bool{}
		for _, key := range keys {
			set[key] = true
		}
		for key := range values {
			if !set[key] {
				return fmt.Errorf("unknown tool argument %s", key)
			}
		}
		return nil
	}
	stringValue := func(key string) string {
		value, _ := values[key].(string)
		return value
	}
	boolValue := func(key string) bool {
		value, _ := values[key].(bool)
		return value
	}
	switch name {
	case "l7_v1_onboard":
		if err := allowed("action"); err != nil {
			return "", nil, err
		}
		action := stringValue("action")
		if action != "status" && action != "apply" {
			return "", nil, errors.New("onboard action must be status or apply")
		}
		return "onboard", []string{"--" + action}, nil
	case "l7_v1_provider_discovery":
		if err := allowed("action"); err != nil {
			return "", nil, err
		}
		action := stringValue("action")
		if action != "list" && action != "probe" {
			return "", nil, errors.New("provider action must be list or probe")
		}
		return "providers", []string{action}, nil
	case "l7_v1_route_explain":
		if err := allowed("task", "complexity", "risk", "context", "tools", "edit", "resume", "review", "language", "work_kind", "prior_failures", "implementer_provider", "implementer_model"); err != nil {
			return "", nil, err
		}
		arguments := []string{"explain", "--task", stringValue("task")}
		for _, pair := range [][2]string{{"complexity", "--complexity"}, {"language", "--language"}, {"work_kind", "--work-kind"}, {"implementer_provider", "--implementer-provider"}, {"implementer_model", "--implementer-model"}} {
			if value := stringValue(pair[0]); value != "" {
				arguments = append(arguments, pair[1], value)
			}
		}
		for _, pair := range [][3]string{{"tools", "--tools", "--no-tools"}, {"edit", "--edit", "--no-edit"}} {
			if raw, exists := values[pair[0]]; exists {
				if enabled, ok := raw.(bool); ok {
					if enabled {
						arguments = append(arguments, pair[1])
					} else {
						arguments = append(arguments, pair[2])
					}
				}
			}
		}
		for _, pair := range [][2]string{{"resume", "--resume"}, {"review", "--review"}} {
			if boolValue(pair[0]) {
				arguments = append(arguments, pair[1])
			}
		}
		for _, pair := range [][2]string{{"risk", "--risk"}, {"context", "--context"}, {"prior_failures", "--prior-failures"}} {
			if number, ok := values[pair[0]].(float64); ok {
				arguments = append(arguments, pair[1], fmt.Sprintf("%.0f", number))
			}
		}
		return "route", arguments, nil
	case "l7_v1_memory":
		if err := allowed("action", "query"); err != nil {
			return "", nil, err
		}
		action := stringValue("action")
		switch action {
		case "incremental", "rebuild":
			return "sync", []string{"--" + action}, nil
		case "query":
			if stringValue("query") == "" {
				return "", nil, errors.New("memory query is required")
			}
			return "sync", []string{"--query", stringValue("query")}, nil
		default:
			return "", nil, errors.New("memory action is invalid")
		}
	case "l7_v1_cyber":
		if err := allowed("action", "active", "export", "report"); err != nil {
			return "", nil, err
		}
		if stringValue("action") == "remediate" {
			if stringValue("report") == "" {
				return "", nil, errors.New("Cyber report is required")
			}
			return "cyber", []string{"remediate", "--report", stringValue("report")}, nil
		}
		if stringValue("action") != "audit" {
			return "", nil, errors.New("Cyber action is invalid")
		}
		arguments := []string{}
		if boolValue("active") {
			arguments = append(arguments, "--active")
		}
		if value := stringValue("export"); value != "" {
			arguments = append(arguments, "--export", value)
		}
		return "cyber", arguments, nil
	case "l7_v1_crew":
		if err := allowed("action", "objective", "target", "deliver", "commands", "plan", "digest", "owner", "role", "confirm", "since", "timeout", "decision", "choice", "task", "head"); err != nil {
			return "", nil, err
		}
		switch action := stringValue("action"); action {
		case "status", "decisions", "resume", "cancel":
			return "crew", []string{action}, nil
		case "attach", "release":
			return "crew", []string{action, "--task", stringValue("task")}, nil
		case "merge":
			arguments := []string{"merge", "--task", stringValue("task"), "--head", stringValue("head")}
			if boolValue("confirm") {
				arguments = append(arguments, "--confirm")
			}
			return "crew", arguments, nil
		case "plan":
			arguments := []string{"plan", "--objective", stringValue("objective")}
			if target := stringValue("target"); target != "" {
				arguments = append(arguments, "--target", target)
			}
			if deliver := stringValue("deliver"); deliver != "" {
				arguments = append(arguments, "--deliver", deliver)
			}
			if commands, ok := values["commands"].([]any); ok {
				for _, raw := range commands {
					encoded, _ := json.Marshal(raw)
					arguments = append(arguments, "--command-json", string(encoded))
				}
			}
			return "crew", arguments, nil
		case "start":
			arguments := []string{"start", "--plan", stringValue("plan"), "--digest", stringValue("digest"), "--owner", stringValue("owner"), "--role", stringValue("role")}
			if boolValue("confirm") {
				arguments = append(arguments, "--confirm")
			}
			return "crew", arguments, nil
		case "wait":
			arguments := []string{"wait"}
			if since := stringValue("since"); since != "" {
				arguments = append(arguments, "--since", since)
			}
			if timeout, ok := values["timeout"].(float64); ok {
				arguments = append(arguments, "--timeout", fmt.Sprintf("%.0f", timeout))
			}
			return "crew", arguments, nil
		case "answer":
			return "crew", []string{"answer", "--decision", stringValue("decision"), "--choice", stringValue("choice")}, nil
		default:
			return "", nil, errors.New("crew action is invalid")
		}
	default:
		return "", nil, errors.New("unknown Level 7 v1 tool")
	}
}
