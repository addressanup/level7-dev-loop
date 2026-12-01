package headlessworker

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/crew"
	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/orchestrationconfig"
	"github.com/addressanup/level7-dev-loop/internal/l7/domain"
)

type providerCall struct {
	reviewer bool
	session  string
	prompt   string
}

func crewSnapshots() []domain.ProviderSnapshot {
	model := func(id string, cost int) domain.ModelCapability {
		return domain.ModelCapability{ID: id, Languages: []string{"*"}, ContextWindow: 200_000, SupportsTools: true, SupportsEditing: true, SupportsResume: true, Efforts: []domain.ReasoningEffort{domain.EffortHigh}, CostClass: cost, LatencyClass: cost, Verified: true}
	}
	return []domain.ProviderSnapshot{
		{ID: "codex-local", Kind: domain.ProviderKindCodexAppServer, Authentication: domain.AuthAuthenticated, Models: []domain.ModelCapability{model("implementer", 1)}},
		{ID: "claude-local", Kind: domain.ProviderKindClaudeCLI, Authentication: domain.AuthAuthenticated, Models: []domain.ModelCapability{model("reviewer", 2)}},
	}
}

func crewFixture(t *testing.T, objective string) (CrewExecutor, domain.CrewPlan, string, string) {
	t.Helper()
	root, common, base := workerRepository(t)
	workerGit(t, root, "config", "user.name", "Level Seven")
	workerGit(t, root, "config", "user.email", "l7@example.invalid")
	workerGit(t, root, "branch", "l7/crew", base)
	executor, err := NewCrew(root, common, orchestrationconfig.Default())
	if err != nil {
		t.Fatal(err)
	}
	executor.snapshots = func() ([]domain.ProviderSnapshot, bool, error) { return crewSnapshots(), true, nil }
	plan, err := crew.NewPlannerWith(func() time.Time { return time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC) }).Plan(crew.PlanRequest{
		ObjectivePath: "crew.md", Objective: []byte(objective), BaseCommit: base, TargetBranch: "l7/crew", MaxWorkers: 2, RepairRounds: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	return executor, plan, root, base
}

const shipObjective = "## Ship: Fix handler\nPaths: api/**\nVerify: [\"true\"]\nAcceptance: handler returns 200\n"

// advanceTarget commits one file to l7/crew through a temporary worktree.
func advanceTarget(t *testing.T, root, relative, content string) string {
	t.Helper()
	worktree := filepath.Join(t.TempDir(), "target")
	workerGit(t, root, "worktree", "add", "-q", worktree, "l7/crew")
	if err := os.MkdirAll(filepath.Dir(filepath.Join(worktree, relative)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worktree, relative), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	workerGit(t, worktree, "add", relative)
	workerGit(t, worktree, "commit", "-q", "-m", "chore: advance target")
	head := strings.TrimSpace(workerGit(t, worktree, "rev-parse", "HEAD"))
	workerGit(t, root, "worktree", "remove", "--force", worktree)
	return head
}

func writeWorktreeFile(t *testing.T, worktree, relative, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(worktree, relative)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worktree, relative), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCrewShipRepairsInSameSessionThenMergesAfterRebase(t *testing.T) {
	executor, plan, root, _ := crewFixture(t, shipObjective)
	var calls []providerCall
	executor.provider = func(_ context.Context, worktree string, _ domain.RouteDecision, prompt, session string, reviewer bool, _ []string, _ [][]string) (providerResult, error) {
		calls = append(calls, providerCall{reviewer: reviewer, session: session, prompt: prompt})
		if reviewer {
			return providerResult{SessionID: "review-1", Summary: "meets the criteria", Decision: domain.DecisionGO}, nil
		}
		content := "package api // bug\n"
		if len(calls) > 1 {
			content = "package api // fixed\n"
		}
		writeWorktreeFile(t, worktree, "api/handler.go", content)
		return providerResult{SessionID: "session-1", Summary: "changed the handler"}, nil
	}
	executor.verify = func(_ context.Context, worktree string, _ []domain.VerificationCommand) ([]domain.CheckResult, string, error) {
		data, _ := os.ReadFile(filepath.Join(worktree, "api", "handler.go"))
		if strings.Contains(string(data), "bug") {
			return []domain.CheckResult{{Name: "crew-01", ExitCode: 1, Code: "L7-VERIFY-001"}}, "stdout:\nexpected 200, got 500\n", context.DeadlineExceeded
		}
		return []domain.CheckResult{{Name: "crew-01", Passed: true}}, "", nil
	}
	task := plan.Tasks[0]
	built, err := executor.Build(context.Background(), plan, task, domain.CrewCheckpoint{})
	if err != nil || built.Kind != crew.OutcomeBuilt || len(built.CandidateCommit) != 40 {
		t.Fatalf("build = %+v err=%v", built, err)
	}
	if len(calls) != 3 || calls[0].reviewer || calls[1].reviewer || !calls[2].reviewer {
		t.Fatalf("expected implement, repair, review; got %+v", calls)
	}
	if calls[1].session != "session-1" || !strings.Contains(calls[1].prompt, "expected 200, got 500") || !strings.Contains(calls[1].prompt, "Never weaken") {
		t.Fatalf("repair must resume the same session with the failure output: %+v", calls[1])
	}
	moved := advanceTarget(t, root, "docs/notes.md", "notes\n")
	checkpoint := domain.CrewCheckpoint{CandidateCommit: built.CandidateCommit}
	merged, err := executor.Integrate(context.Background(), plan, task, checkpoint)
	if err != nil || merged.Kind != crew.OutcomeMerged {
		t.Fatalf("integrate = %+v err=%v", merged, err)
	}
	target := strings.TrimSpace(workerGit(t, root, "rev-parse", "l7/crew"))
	if target != merged.CandidateCommit || strings.TrimSpace(workerGit(t, root, "merge-base", "--is-ancestor", moved, target)) != "" {
		t.Fatalf("target %s must be the rebased candidate %s on top of %s", target, merged.CandidateCommit, moved)
	}
	if strings.TrimSpace(workerGit(t, root, "show", "l7/crew:api/handler.go")) != "package api // fixed" {
		t.Fatal("merged target does not contain the repaired handler")
	}
	if status := workerGit(t, root, "status", "--porcelain"); strings.TrimSpace(status) != "" {
		t.Fatalf("the user's checkout was modified: %q", status)
	}
}

func TestCrewShipStopsOnOutOfScopeChange(t *testing.T) {
	executor, plan, _, _ := crewFixture(t, shipObjective)
	executor.provider = func(_ context.Context, worktree string, _ domain.RouteDecision, _, _ string, _ bool, _ []string, _ [][]string) (providerResult, error) {
		writeWorktreeFile(t, worktree, "README.md", "rewritten\n")
		return providerResult{SessionID: "s", Summary: "done"}, nil
	}
	executor.verify = func(context.Context, string, []domain.VerificationCommand) ([]domain.CheckResult, string, error) {
		t.Fatal("verification ran for an out-of-scope change")
		return nil, "", nil
	}
	outcome, err := executor.Build(context.Background(), plan, plan.Tasks[0], domain.CrewCheckpoint{})
	if err != nil || outcome.Kind != crew.OutcomeDecision || outcome.Decision != domain.CrewDecisionScopeExpanded || !strings.Contains(outcome.Message, "README.md") {
		t.Fatalf("outcome = %+v err=%v", outcome, err)
	}
}

func TestCrewIntegrateTurnsConflictIntoDecision(t *testing.T) {
	executor, plan, root, _ := crewFixture(t, shipObjective)
	executor.provider = func(_ context.Context, worktree string, _ domain.RouteDecision, _, _ string, reviewer bool, _ []string, _ [][]string) (providerResult, error) {
		if reviewer {
			return providerResult{SessionID: "r", Summary: "ok", Decision: domain.DecisionGO}, nil
		}
		writeWorktreeFile(t, worktree, "api/handler.go", "package api // crew\n")
		return providerResult{SessionID: "s", Summary: "done"}, nil
	}
	executor.verify = func(context.Context, string, []domain.VerificationCommand) ([]domain.CheckResult, string, error) {
		return []domain.CheckResult{{Name: "crew-01", Passed: true}}, "", nil
	}
	built, err := executor.Build(context.Background(), plan, plan.Tasks[0], domain.CrewCheckpoint{})
	if err != nil || built.Kind != crew.OutcomeBuilt {
		t.Fatalf("build = %+v err=%v", built, err)
	}
	advanceTarget(t, root, "api/handler.go", "package api // other\n")
	outcome, err := executor.Integrate(context.Background(), plan, plan.Tasks[0], domain.CrewCheckpoint{})
	if err != nil || outcome.Kind != crew.OutcomeDecision || outcome.Decision != domain.CrewDecisionConflict || !strings.Contains(outcome.Message, "api/handler.go") {
		t.Fatalf("outcome = %+v err=%v", outcome, err)
	}
	head := strings.TrimSpace(workerGit(t, built.Worktree, "rev-parse", "HEAD"))
	if head != built.CandidateCommit {
		t.Fatalf("aborted rebase must leave the candidate untouched: %s != %s", head, built.CandidateCommit)
	}
}

func TestCrewScoutIsReadOnly(t *testing.T) {
	executor, plan, _, _ := crewFixture(t, "## Scout: Why is CI slow?\nAcceptance: report names the slowest job\n")
	executor.provider = func(_ context.Context, _ string, route domain.RouteDecision, _, _ string, reviewer bool, scope []string, _ [][]string) (providerResult, error) {
		if !reviewer || len(scope) != 0 {
			t.Fatalf("scout must run read-only without write scope: reviewer=%t scope=%v", reviewer, scope)
		}
		return providerResult{SessionID: "scout", Summary: "The slowest job is lint (README.md:1).", Decision: domain.DecisionGO}, nil
	}
	outcome, err := executor.Build(context.Background(), plan, plan.Tasks[0], domain.CrewCheckpoint{})
	if err != nil || outcome.Kind != crew.OutcomeReported || !strings.Contains(outcome.Report, "# Why is CI slow?") || !strings.Contains(outcome.Report, "Result: answered") || !strings.Contains(outcome.Report, "README.md:1") {
		t.Fatalf("outcome = %+v err=%v", outcome, err)
	}
	executor.provider = func(_ context.Context, worktree string, _ domain.RouteDecision, _, _ string, _ bool, _ []string, _ [][]string) (providerResult, error) {
		writeWorktreeFile(t, worktree, "scratch.txt", "x\n")
		return providerResult{SessionID: "scout", Summary: "done", Decision: domain.DecisionGO}, nil
	}
	outcome, err = executor.Build(context.Background(), plan, plan.Tasks[0], domain.CrewCheckpoint{Attempt: 1})
	if err != nil || outcome.Kind != crew.OutcomeDecision || outcome.Decision != domain.CrewDecisionScopeExpanded {
		t.Fatalf("a writing scout was accepted: %+v err=%v", outcome, err)
	}
}

func TestCrewReviewExcludesEveryModelThatImplementedTheAttempt(t *testing.T) {
	executor, plan, _, _ := crewFixture(t, shipObjective)
	task := plan.Tasks[0]
	var implementers, reviewers []string
	executor.provider = func(_ context.Context, worktree string, route domain.RouteDecision, _, _ string, reviewer bool, _ []string, _ [][]string) (providerResult, error) {
		if reviewer {
			reviewers = append(reviewers, route.ModelID)
			return providerResult{SessionID: "review", Summary: "ok", Decision: domain.DecisionGO}, nil
		}
		implementers = append(implementers, route.ModelID)
		content := "package api // partial\n"
		if route.ModelID == "reviewer" {
			content = "package api // fixed\n"
		}
		writeWorktreeFile(t, worktree, "api/handler.go", content)
		return providerResult{SessionID: "session-" + route.ModelID, Summary: "worked"}, nil
	}
	executor.verify = func(_ context.Context, worktree string, _ []domain.VerificationCommand) ([]domain.CheckResult, string, error) {
		data, _ := os.ReadFile(filepath.Join(worktree, "api", "handler.go"))
		if !strings.Contains(string(data), "fixed") {
			return []domain.CheckResult{{Name: "crew-01", ExitCode: 1, Code: "L7-VERIFY-001"}}, "stdout:\nstill broken\n", context.DeadlineExceeded
		}
		return []domain.CheckResult{{Name: "crew-01", Passed: true}}, "", nil
	}
	first, err := executor.Build(context.Background(), plan, task, domain.CrewCheckpoint{})
	if err != nil || first.Kind != crew.OutcomeFailed {
		t.Fatalf("first implementer must exhaust its repair rounds: %+v err=%v", first, err)
	}
	second, err := executor.Build(context.Background(), plan, task, domain.CrewCheckpoint{})
	if err != nil || second.Kind != crew.OutcomeDecision || second.Decision != domain.CrewDecisionBlocked || !strings.Contains(second.Message, "independent of every model") {
		t.Fatalf("both models implemented the attempt, so neither may review it: %+v err=%v implementers=%v reviewers=%v", second, err, implementers, reviewers)
	}
	if len(reviewers) != 0 || !reflect.DeepEqual(implementers, []string{"implementer", "implementer", "implementer", "reviewer"}) {
		t.Fatalf("implementers=%v reviewers=%v", implementers, reviewers)
	}
	snapshots := withoutModels(crewSnapshots(), []string{"codex-local/implementer"})
	if len(snapshots[0].Models) != 0 || len(snapshots[1].Models) != 1 || len(crewSnapshots()[0].Models) != 1 {
		t.Fatalf("withoutModels must filter a copy: %+v", snapshots)
	}
}

func passingWhenFixed(t *testing.T) func(context.Context, string, []domain.VerificationCommand) ([]domain.CheckResult, string, error) {
	return func(_ context.Context, worktree string, _ []domain.VerificationCommand) ([]domain.CheckResult, string, error) {
		data, _ := os.ReadFile(filepath.Join(worktree, "api", "handler.go"))
		if !strings.Contains(string(data), "fixed") {
			return []domain.CheckResult{{Name: "crew-01", ExitCode: 1, Code: "L7-VERIFY-001"}}, "stdout:\nstill broken\n", context.DeadlineExceeded
		}
		return []domain.CheckResult{{Name: "crew-01", Passed: true}}, "", nil
	}
}

func TestCrewReleasedOwnerFixIsVerifiedCommittedAndReviewed(t *testing.T) {
	executor, plan, _, _ := crewFixture(t, shipObjective)
	task := plan.Tasks[0]
	implementerCalls := 0
	executor.provider = func(_ context.Context, worktree string, _ domain.RouteDecision, _, _ string, reviewer bool, _ []string, _ [][]string) (providerResult, error) {
		if reviewer {
			return providerResult{SessionID: "review", Summary: "owner fix meets the criteria", Decision: domain.DecisionGO}, nil
		}
		implementerCalls++
		writeWorktreeFile(t, worktree, "api/handler.go", "package api // bug\n")
		return providerResult{SessionID: "session-1", Summary: "tried"}, nil
	}
	executor.verify = passingWhenFixed(t)
	failedBuild, err := executor.Build(context.Background(), plan, task, domain.CrewCheckpoint{})
	if err != nil || failedBuild.Kind != crew.OutcomeFailed || failedBuild.SessionID != "session-1" || implementerCalls != 3 {
		t.Fatalf("unrepaired build = %+v calls=%d err=%v", failedBuild, implementerCalls, err)
	}
	progress, err := executor.loadCrewProgress(plan, task, 0)
	if err != nil {
		t.Fatal(err)
	}
	writeWorktreeFile(t, progress.Worktree, "api/handler.go", "package api // fixed by the owner\n")
	workerGit(t, progress.Worktree, "add", "api/handler.go")
	built, err := executor.Build(context.Background(), plan, task, domain.CrewCheckpoint{OwnerEdited: true})
	if err != nil || built.Kind != crew.OutcomeBuilt || implementerCalls != 3 {
		t.Fatalf("owner fix must be verified and reviewed without the implementer: %+v calls=%d err=%v", built, implementerCalls, err)
	}
	if content := workerGit(t, progress.Worktree, "show", built.CandidateCommit+":api/handler.go"); !strings.Contains(content, "fixed by the owner") {
		t.Fatalf("candidate does not contain the owner fix: %q", content)
	}
	if status := workerGit(t, progress.Worktree, "status", "--porcelain"); strings.TrimSpace(status) != "" {
		t.Fatalf("owner changes were not committed cleanly: %q", status)
	}
}

func TestCrewReleasedOwnerCommitOutsideScopeIsRefused(t *testing.T) {
	executor, plan, _, _ := crewFixture(t, shipObjective)
	task := plan.Tasks[0]
	executor.provider = func(_ context.Context, worktree string, _ domain.RouteDecision, _, _ string, reviewer bool, _ []string, _ [][]string) (providerResult, error) {
		if reviewer {
			return providerResult{SessionID: "review", Summary: "ok", Decision: domain.DecisionGO}, nil
		}
		writeWorktreeFile(t, worktree, "api/handler.go", "package api // fixed\n")
		return providerResult{SessionID: "session-1", Summary: "fixed"}, nil
	}
	executor.verify = passingWhenFixed(t)
	built, err := executor.Build(context.Background(), plan, task, domain.CrewCheckpoint{})
	if err != nil || built.Kind != crew.OutcomeBuilt {
		t.Fatalf("build = %+v err=%v", built, err)
	}
	untouched, err := executor.Build(context.Background(), plan, task, domain.CrewCheckpoint{OwnerEdited: true})
	if err != nil || untouched.Kind != crew.OutcomeBuilt || untouched.CandidateCommit != built.CandidateCommit {
		t.Fatalf("an untouched release must resume as built: %+v err=%v", untouched, err)
	}
	writeWorktreeFile(t, built.Worktree, "README.md", "owner rewrite\n")
	workerGit(t, built.Worktree, "commit", "-q", "-am", "docs: owner rewrite")
	outcome, err := executor.Build(context.Background(), plan, task, domain.CrewCheckpoint{OwnerEdited: true})
	if err != nil || outcome.Kind != crew.OutcomeDecision || outcome.Decision != domain.CrewDecisionScopeExpanded || !strings.Contains(outcome.Message, "README.md") {
		t.Fatalf("an owner commit outside scope was accepted: %+v err=%v", outcome, err)
	}
}

func TestCrewInterruptedAttemptNamesItsRouteSessionAndWorktree(t *testing.T) {
	executor, plan, _, _ := crewFixture(t, shipObjective)
	task := plan.Tasks[0]
	recorded := ""
	executor.provider = func(context.Context, string, domain.RouteDecision, string, string, bool, []string, [][]string) (providerResult, error) {
		if progress, err := executor.loadCrewProgress(plan, task, 0); err == nil {
			recorded = strings.Join(progress.Contributors, ",")
		}
		return providerResult{SessionID: "thread-1"}, context.Canceled
	}
	outcome, err := executor.Build(context.Background(), plan, task, domain.CrewCheckpoint{})
	if err != nil || outcome.Kind != crew.OutcomeFailed || recorded != "codex-local/implementer" {
		t.Fatalf("the implementer must be durable before it runs: recorded=%q outcome=%+v err=%v", recorded, outcome, err)
	}
	if outcome.ProviderID != "codex-local" || outcome.SessionID != "thread-1" || !strings.HasSuffix(outcome.Worktree, task.ID+"-a0") {
		t.Fatalf("an interrupted attempt must name what the owner would resume: %+v", outcome)
	}
}

func TestCrewScopeProtectedRejectsControlPaths(t *testing.T) {
	for _, pattern := range []string{
		".github/**", ".github/workflows/ci.yml", ".GitHub/Workflows/ci.yml",
		".l7/**", ".l7/orchestration.json", ".L7/extra.json",
		"AGENTS.md", "agents.md", "CLAUDE.md", "Claude.MD",
		".git/**", ".GIT/config", "config/.env", "secrets/credentials.json",
	} {
		if _, found := CrewScopeProtected([]string{"docs/**", pattern}); !found {
			t.Fatalf("protected scope %q accepted", pattern)
		}
		if !strings.HasSuffix(pattern, "/**") && !protected(pattern) {
			t.Fatalf("runtime protected(%q) returned false", pattern)
		}
	}
	if pattern, found := CrewScopeProtected([]string{"docs/**", "api/**", ".github/ISSUE_TEMPLATE/bug.md"}); found {
		t.Fatalf("ordinary scope rejected: %q", pattern)
	}
}

func TestCrewReviewNoGoExhaustsRepairRoundsAndIncrementsReviewFailures(t *testing.T) {
	executor, plan, _, _ := crewFixture(t, shipObjective)
	task := plan.Tasks[0]
	var implCalls, reviewCalls int
	executor.provider = func(_ context.Context, worktree string, _ domain.RouteDecision, _, _ string, reviewer bool, _ []string, _ [][]string) (providerResult, error) {
		if reviewer {
			reviewCalls++
			return providerResult{SessionID: "review-1", Summary: "still missing edge case", Decision: domain.DecisionNoGO}, nil
		}
		implCalls++
		writeWorktreeFile(t, worktree, "api/handler.go", "package api // attempt "+strings.Repeat("x", implCalls)+"\n")
		return providerResult{SessionID: "session-1", Summary: "updated handler"}, nil
	}
	executor.verify = func(context.Context, string, []domain.VerificationCommand) ([]domain.CheckResult, string, error) {
		return []domain.CheckResult{{Name: "crew-01", Passed: true}}, "", nil
	}
	outcome, err := executor.Build(context.Background(), plan, task, domain.CrewCheckpoint{})
	if err != nil || outcome.Kind != crew.OutcomeFailed || !strings.Contains(outcome.Message, "NO_GO") {
		t.Fatalf("expected bounded review:no-go failure, got outcome=%+v err=%v", outcome, err)
	}
	// With RepairRounds=2: initial impl+review plus 2 review-repair cycles = 3 impls and 3 reviews.
	if implCalls != 3 || reviewCalls != 3 {
		t.Fatalf("expected 3 implement and 3 review calls (bounded by RepairRounds=2), got impl=%d review=%d", implCalls, reviewCalls)
	}
	progress, err := executor.loadCrewProgress(plan, task, 0)
	if err != nil {
		t.Fatal(err)
	}
	if progress.ReviewFailures != 1 || progress.ReviewRepairRounds != 0 {
		t.Fatalf("expected ReviewFailures=1 and ReviewRepairRounds=0 after exhaustion, got %+v", progress)
	}
}

func TestCrewCommitSubjectIsConventional(t *testing.T) {
	for _, title := range []string{"Fix login", "Fix\tlogin\x00now", strings.Repeat("Long title ", 40), "Überprüfung der Anmeldung"} {
		subject := crewCommitSubject(domain.CrewTask{ID: "crew-0123456789ab-t01", Title: title})
		if !domain.ConventionalSubject(subject) || !strings.HasPrefix(subject, "feat(crew): ") {
			t.Fatalf("subject %q for title %q is not conventional", subject, title)
		}
	}
}

func TestCrewPromptsCarryTaskContextAndRules(t *testing.T) {
	task := domain.CrewTask{ID: "crew-0123456789ab-t01", Shape: domain.CrewShip, Title: "Fix login", Objective: "Fix the flaky login test.", AcceptanceCriteria: []string{"passes 20 runs"}, AllowedPaths: []string{"auth/**"}, Verification: [][]string{{"go", "test", "./auth/..."}}}
	repair := crewRepairPrompt(task, "Check `go test ./auth/...` exited with code 1")
	for _, want := range []string{"Fix the cause, not the symptom", "exited with code 1", "auth/**", "go test ./auth/...", "passes 20 runs", "Never weaken"} {
		if !strings.Contains(repair, want) {
			t.Fatalf("repair prompt lacks %q:\n%s", want, repair)
		}
	}
	review := crewReviewPrompt(task, strings.Repeat("a", 40), strings.Repeat("b", 40))
	if !strings.Contains(review, "git diff "+strings.Repeat("a", 40)+" "+strings.Repeat("b", 40)) || !strings.Contains(review, "NO_GO") {
		t.Fatalf("review prompt is incomplete:\n%s", review)
	}
	reviewWithDiff := crewReviewPromptWithDiff(task, strings.Repeat("a", 40), strings.Repeat("b", 40), "+fixed line")
	if !strings.Contains(reviewWithDiff, "```diff") || !strings.Contains(reviewWithDiff, "+fixed line") {
		t.Fatalf("review prompt with diff omitted inline diff:\n%s", reviewWithDiff)
	}
	if strings.Contains(crewScoutPrompt(domain.CrewTask{Title: "x", Objective: "y", AcceptanceCriteria: []string{"z"}}), "You may change") {
		t.Fatal("scout prompt offered write scope")
	}
}
