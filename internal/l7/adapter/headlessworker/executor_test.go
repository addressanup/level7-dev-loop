package headlessworker

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/addressanup/level7-dev-loop/internal/l7/domain"
)

func TestRouteForAttemptAdvancesDeterministicallyWithoutSelfReview(t *testing.T) {
	snapshots := []domain.ProviderSnapshot{
		{ID: "provider-a", Kind: domain.ProviderKindCodexAppServer, Authentication: domain.AuthAuthenticated, Models: []domain.ModelCapability{{ID: "model-a", Languages: []string{"*"}, ContextWindow: 100_000, SupportsTools: true, SupportsEditing: true, SupportsResume: true, Efforts: []domain.ReasoningEffort{domain.EffortHigh}, CostClass: 1, LatencyClass: 1, Verified: true}}},
		{ID: "provider-b", Kind: domain.ProviderKindClaudeCLI, Authentication: domain.AuthAuthenticated, Models: []domain.ModelCapability{{ID: "model-b", Languages: []string{"*"}, ContextWindow: 100_000, SupportsTools: true, SupportsEditing: true, SupportsResume: true, Efforts: []domain.ReasoningEffort{domain.EffortHigh}, CostClass: 2, LatencyClass: 2, Verified: true}}},
		{ID: "provider-c", Kind: domain.ProviderKindOpenAIResponses, Authentication: domain.AuthAuthenticated, Models: []domain.ModelCapability{{ID: "model-c", Languages: []string{"*"}, ContextWindow: 100_000, SupportsTools: true, SupportsEditing: true, SupportsResume: true, Efforts: []domain.ReasoningEffort{domain.EffortHigh}, CostClass: 3, LatencyClass: 3, Verified: true}}},
	}
	task := domain.TaskProfile{Schema: domain.OrchestrationSchema, ID: "wave/implement", Complexity: domain.ComplexityC3, RiskTier: domain.TierProduct, ContextTokens: 64_000, NeedsTools: true, NeedsEditing: true, NeedsResume: true}
	first := routeForAttempt(task, snapshots, 0)
	second := routeForAttempt(task, snapshots, 1)
	last := routeForAttempt(task, snapshots, 99)
	if first.ProviderID != "provider-a" || second.ProviderID != "provider-b" || last.ProviderID != "provider-c" || len(second.Escalations) != 1 {
		t.Fatalf("first=%#v second=%#v last=%#v", first, second, last)
	}
	review := task
	review.ID, review.NeedsEditing, review.NeedsResume, review.IndependentReview = "wave/review", false, false, true
	review.ImplementerProvider, review.ImplementerModel = "provider-a", "model-a"
	if selected := routeForAttempt(review, snapshots, 0); selected.ProviderID == "provider-a" && selected.ModelID == "model-a" {
		t.Fatalf("implementer selected as reviewer: %#v", selected)
	}
}

func workerRepository(t *testing.T) (string, string, string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	workerGit(t, root, "init", "-q")
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("initial\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	workerGit(t, root, "add", "README.md")
	workerGit(t, root, "-c", "user.name=Level Seven", "-c", "user.email=l7@example.invalid", "commit", "-q", "-m", "initial")
	base := strings.TrimSpace(workerGit(t, root, "rev-parse", "HEAD"))
	common := strings.TrimSpace(workerGit(t, root, "rev-parse", "--git-common-dir"))
	if !filepath.IsAbs(common) {
		common = filepath.Join(root, common)
	}
	common, err = filepath.EvalSymlinks(common)
	if err != nil {
		t.Fatal(err)
	}
	return root, common, base
}

func workerGit(t *testing.T, root string, arguments ...string) string {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", root}, arguments...)...)
	command.Env = append(os.Environ(), "LC_ALL=C", "GIT_TERMINAL_PROMPT=0")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", arguments, err, output)
	}
	return string(output)
}
