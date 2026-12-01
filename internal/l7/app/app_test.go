package app

import (
	"context"
	"strings"
	"testing"

	"github.com/addressanup/level7-dev-loop/internal/l7/domain"
)

func TestExecuteHelpAndVersionReturnSchemaFourPass(t *testing.T) {
	application := New("test-version")
	for _, command := range []domain.Command{domain.CommandHelp, domain.CommandVersion} {
		result := application.Execute(context.Background(), command)
		if result.Schema != domain.ResultSchema || result.Outcome != domain.OutcomePass || result.Code != "L7-CLI-000" || result.State != "available" || result.Version != "test-version" || result.ExitCode() != 0 {
			t.Fatalf("command %q: unexpected result: %+v", command, result)
		}
	}
	unknown := application.Execute(context.Background(), domain.Command("unknown"))
	if unknown.Outcome != domain.OutcomeFailed || unknown.Code != "L7-CLI-001" || unknown.ExitCode() != 1 {
		t.Fatalf("unknown command result: %+v", unknown)
	}
}

func TestExecuteStopsBeforeWorkWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result := New("test-version").Execute(ctx, domain.CommandVersion)
	if result.Outcome != domain.OutcomeCancelled || result.Code != "L7-CLI-003" || result.ExitCode() != 130 {
		t.Fatalf("cancelled execution advanced: %+v", result)
	}
}

func TestNewUsesDeterministicDevelopmentVersion(t *testing.T) {
	result := New("  ").Execute(context.Background(), domain.CommandVersion)
	if result.Version != developmentVersion {
		t.Fatalf("version=%q, want %q", result.Version, developmentVersion)
	}
}

func TestInvalidPreservesBoundedCommandContext(t *testing.T) {
	command := "--" + string(make([]byte, maxCommandBytes*2))
	result := New("test-version").Invalid(command, "unknown flag")
	if result.Outcome != domain.OutcomeFailed || len(result.Command) != maxCommandBytes || result.Message != "unknown flag" || result.Next != "run l7 help" {
		t.Fatalf("unexpected invalid result: %+v", result)
	}
}

func TestHelpListsAllOrchestrationAndPluginSurfaces(t *testing.T) {
	result := New("1.1.0").Execute(context.Background(), domain.CommandHelp)
	joined := strings.Join(result.Details, "\n")
	for _, required := range []string{"onboard", "providers", "route", "sync", "cyber", "crew", "mcp", "plugin"} {
		if !strings.Contains(joined, required) {
			t.Fatalf("l7 help missing %q:\n%s", required, joined)
		}
	}
}
