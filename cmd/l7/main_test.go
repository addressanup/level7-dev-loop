package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunCommandContract(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		exit     int
		contains []string
	}{
		{"default help", nil, 0, []string{"PASS", `command="help"`, "Usage: l7"}},
		{"help flag", []string{"--help"}, 0, []string{"PASS", `command="help"`}},
		{"version flag", []string{"--version"}, 0, []string{"PASS", `command="version"`, `version="test-version"`}},
		{"version json", []string{"--version", "--json"}, 0, []string{`"schema":4`, `"outcome":"PASS"`, `"code":"L7-CLI-000"`, `"command":"version"`, `"version":"test-version"`, `"details":[]`}},
		{"unknown command", []string{"unknown"}, 1, []string{"FAILED", "L7-CLI-001", `command="unknown"`}},
		{"unknown flag", []string{"help", "--unsafe"}, 1, []string{"FAILED", "unknown flag"}},
		{"json after unknown flag", []string{"--unsafe", "--json"}, 1, []string{`"outcome":"FAILED"`, `"message":"unknown flag"`}},
		{"extra command", []string{"help", "version"}, 1, []string{"FAILED", "command does not accept options"}},
		{"too many arguments", make([]string, maxArguments+1), 1, []string{"FAILED", "too many arguments"}},
		{"oversized argument", []string{strings.Repeat("x", maxArgumentBytes+1)}, 1, []string{"FAILED", "argument exceeds size limit"}},
		{"duplicate json", []string{"--json", "version", "--json"}, 1, []string{`"outcome":"FAILED"`, `"message":"duplicate --json flag"`}},
	}
	previous := version
	version = "test-version"
	t.Cleanup(func() { version = previous })
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			exit := run(context.Background(), test.args, &stdout, &stderr)
			if exit != test.exit {
				t.Fatalf("exit=%d, want %d; stdout=%q stderr=%q", exit, test.exit, stdout.String(), stderr.String())
			}
			if stderr.Len() != 0 {
				t.Fatalf("unexpected stderr: %q", stderr.String())
			}
			for _, substring := range test.contains {
				if !strings.Contains(stdout.String(), substring) {
					t.Fatalf("stdout=%q, want substring %q", stdout.String(), substring)
				}
			}
		})
	}
}

func cliRepository(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cliGit(t, root, "init", "-q")
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("initial\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	commitAll(t, root, "initial")
	return root
}

func commitAll(t *testing.T, repository, message string) {
	t.Helper()
	cliGit(t, repository, "add", "-A")
	cliGit(t, repository, "-c", "user.name=Level Seven", "-c", "user.email=l7@example.invalid", "commit", "-q", "-m", message)
}

func cliGit(t *testing.T, repository string, arguments ...string) string {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", repository}, arguments...)...)
	command.Env = append(os.Environ(), "LC_ALL=C", "GIT_TERMINAL_PROMPT=0")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", arguments, err, output)
	}
	return string(output)
}

func TestRunHonorsCancellationBeforeExecution(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stdout, stderr bytes.Buffer
	if exit := run(ctx, []string{"version"}, &stdout, &stderr); exit != 130 || !strings.HasPrefix(stdout.String(), "CANCELLED ") || stderr.Len() != 0 {
		t.Fatalf("exit=%d stdout=%q stderr=%q", exit, stdout.String(), stderr.String())
	}
}

func TestRunOutputDoesNotDependOnWriterType(t *testing.T) {
	var buffer bytes.Buffer
	var builder strings.Builder
	if exit := run(context.Background(), []string{"version"}, &buffer, ioDiscard{}); exit != 0 {
		t.Fatalf("buffer exit=%d", exit)
	}
	if exit := run(context.Background(), []string{"version"}, &builder, ioDiscard{}); exit != 0 {
		t.Fatalf("builder exit=%d", exit)
	}
	if buffer.String() != builder.String() {
		t.Fatalf("writer-dependent output: buffer=%q builder=%q", buffer.String(), builder.String())
	}
}

func TestRunReportsOutputFailureOnStderr(t *testing.T) {
	for _, writer := range []interface{ Write([]byte) (int, error) }{errorWriter{}, shortWriter{}} {
		var stderr bytes.Buffer
		if exit := run(context.Background(), []string{"version"}, writer, &stderr); exit != 1 || !strings.Contains(stderr.String(), "L7-CLI-002") {
			t.Fatalf("writer=%T exit=%d stderr=%q", writer, exit, stderr.String())
		}
	}
}

type errorWriter struct{}

func (errorWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

type shortWriter struct{}

func (shortWriter) Write(data []byte) (int, error) { return len(data) / 2, nil }

type ioDiscard struct{}

func (ioDiscard) Write(data []byte) (int, error) { return len(data), nil }
