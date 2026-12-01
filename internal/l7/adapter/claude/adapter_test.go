package claude

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	processadapter "github.com/addressanup/level7-dev-loop/internal/l7/adapter/process"
	"github.com/addressanup/level7-dev-loop/internal/l7/domain"
)

func TestSessionArgumentsPreserveHostLoginAndDenyShell(t *testing.T) {
	assignment := SessionAssignment{Model: "sonnet", Effort: domain.EffortHigh, Prompt: "Implement.", SessionID: "session-1"}
	arguments := sessionArguments(assignment)
	joined := strings.Join(arguments, " ")
	if !strings.Contains(joined, "--safe-mode") || !strings.Contains(joined, "--input-format text") || strings.Contains(joined, "--bare") || strings.Contains(joined, "--restricted") || !strings.Contains(joined, "--resume session-1") || !strings.Contains(joined, "--tools Read,Glob,Grep,Edit,Write") || !strings.Contains(joined, "--disallowedTools Bash,") {
		t.Fatalf("unsafe Claude session arguments: %#v", arguments)
	}
	for _, argument := range arguments {
		if argument == assignment.Prompt {
			t.Fatalf("prompt must be sent on stdin, not CLI arguments: %#v", arguments)
		}
	}
	reviewer := strings.Join(sessionArguments(SessionAssignment{Model: "sonnet", Effort: domain.EffortHigh, Prompt: "Review.", Reviewer: true}), " ")
	if !strings.Contains(reviewer, "--permission-mode plan") || !strings.Contains(reviewer, "--tools Read,Glob,Grep") || strings.Contains(reviewer, "--tools Read,Glob,Grep,Edit") {
		t.Fatalf("unsafe reviewer arguments: %s", reviewer)
	}
}

func TestRunSessionSendsLargePromptViaStdin(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	captured := filepath.Join(root, "stdin.txt")
	script := filepath.Join(root, "fake-claude")
	body := "#!/bin/sh\ncat >" + captured + "\nprintf '{\"type\":\"result\",\"subtype\":\"success\",\"is_error\":false,\"session_id\":\"sess-large\",\"structured_output\":{\"schema\":1,\"outcome\":\"complete\",\"summary\":\"ok\",\"findings\":[]}}\\n'\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	// Exceeds process.MaxArgumentBytes (4096) to prove stdin transport.
	prompt := strings.Repeat("repair context line with failure details\n", 400)
	if len(prompt) <= processadapter.MaxArgumentBytes {
		t.Fatalf("test prompt length %d must exceed MaxArgumentBytes %d", len(prompt), processadapter.MaxArgumentBytes)
	}
	result, err := RunSession(context.Background(), SessionAssignment{
		Executable: script, Root: root, Model: "sonnet", Effort: domain.EffortHigh, Prompt: prompt,
	})
	if err != nil || result.SessionID != "sess-large" || result.Summary != "ok" {
		t.Fatalf("RunSession()=%+v err=%v", result, err)
	}
	got, err := os.ReadFile(captured)
	if err != nil || string(got) != prompt {
		t.Fatalf("stdin captured %d bytes (err=%v), want %d", len(got), err, len(prompt))
	}
}

func TestParseSessionTerminalEnforcesRoleContract(t *testing.T) {
	if terminal, err := parseSessionTerminal([]byte(`{"schema":1,"outcome":"complete","summary":"Implemented.","findings":[]}`), false); err != nil || terminal.Summary != "Implemented." || terminal.Decision != "" {
		t.Fatalf("implementer parse=%+v err=%v", terminal, err)
	}
	if terminal, err := parseSessionTerminal([]byte(`{"schema":1,"outcome":"complete","summary":"Looks good.","findings":[],"decision":"GO"}`), true); err != nil || terminal.Decision != domain.DecisionGO {
		t.Fatalf("reviewer parse=%+v err=%v", terminal, err)
	}
	for _, invalid := range []struct {
		data     string
		reviewer bool
	}{
		{`{"schema":1,"outcome":"complete","summary":"Self-reviewed.","findings":[],"decision":"GO"}`, false},
		{`{"schema":1,"outcome":"complete","summary":"No decision.","findings":[]}`, true},
		{`{"schema":1,"outcome":"blocked","summary":"Blocked GO.","findings":[],"decision":"GO"}`, true},
		{`{"schema":1,"outcome":"complete","summary":"Unknown field.","findings":[],"extra":1}`, false},
		{`not json`, false},
	} {
		if _, err := parseSessionTerminal([]byte(invalid.data), invalid.reviewer); err == nil {
			t.Fatalf("parseSessionTerminal(%s, reviewer=%t) unexpectedly passed", invalid.data, invalid.reviewer)
		}
	}
}

func TestReportedQuotaResetUsesProviderBoundary(t *testing.T) {
	now := time.Date(2026, 8, 31, 0, 0, 0, 0, time.UTC)
	if reset := reportedQuotaReset("Usage limit reached; resets at 2026-08-31T02:00:00Z.", now); reset != "2026-08-31T02:00:00Z" {
		t.Fatalf("timestamp reset=%q", reset)
	}
	if reset := reportedQuotaReset("Rate limit; retry after 15 minutes.", now); reset != "2026-08-31T00:15:00Z" {
		t.Fatalf("duration reset=%q", reset)
	}
}

func FuzzParseSessionTerminal(f *testing.F) {
	f.Add([]byte(`{"schema":1,"outcome":"complete","summary":"Implemented.","findings":[]}`), false)
	f.Add([]byte(`{"schema":1,"outcome":"complete","summary":"No blocker.","findings":[],"decision":"GO"}`), true)
	f.Add([]byte{0xff}, false)
	f.Fuzz(func(t *testing.T, data []byte, reviewer bool) {
		terminal, err := parseSessionTerminal(data, reviewer)
		if err != nil {
			return
		}
		if reviewer && !terminal.Decision.Valid() {
			t.Fatalf("reviewer parse missed decision: %+v", terminal)
		}
		if !reviewer && terminal.Decision != "" {
			t.Fatalf("implementer parse allowed decision: %+v", terminal)
		}
	})
}
