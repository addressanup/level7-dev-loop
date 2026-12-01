// Package headlessworker composes routing, disposable worktrees, provider
// sessions, verification, independent review, and exact-ref local or PR delivery
// for Level 7 crew tasks.
package headlessworker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	claudeadapter "github.com/addressanup/level7-dev-loop/internal/l7/adapter/claude"
	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/codexapp"
	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/gateway"
	gitadapter "github.com/addressanup/level7-dev-loop/internal/l7/adapter/git"
	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/localfile"
	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/memory"
	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/orchestrationconfig"
	processadapter "github.com/addressanup/level7-dev-loop/internal/l7/adapter/process"
	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/state"
	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/toolbroker"
	"github.com/addressanup/level7-dev-loop/internal/l7/domain"
)

type Executor struct {
	root          string
	common        string
	configuration orchestrationconfig.File
	git           gitadapter.Adapter
}

type providerResult struct {
	SessionID string
	Summary   string
	Decision  domain.ReviewDecision
	Quota     bool
	Reset     string
}

func New(root, common string, configuration orchestrationconfig.File) (Executor, error) {
	if !filepath.IsAbs(root) || !filepath.IsAbs(common) || configuration.Validate() != nil {
		return Executor{}, errors.New("crew worker configuration is invalid")
	}
	gitClient, err := gitadapter.New("", gitadapter.DefaultMaxOutput, gitadapter.DefaultMaxPaths)
	if err != nil {
		return Executor{}, err
	}
	return Executor{root: root, common: common, configuration: configuration, git: gitClient}, nil
}

func emptyRoute() domain.RouteDecision {
	return domain.RouteDecision{Candidates: []domain.RouteCandidate{}, Fallbacks: []string{}, Escalations: []string{}}
}

func writePrivateJSON(path string, value any, replace bool) error {
	if err := localfile.EnsureDirectory(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := localfile.EncodeJSON(value)
	if err != nil || len(data) > 4<<20 {
		return errors.New("crew worker record is invalid or unbounded")
	}
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return localfile.AtomicCreate(path, data, 0o600)
	} else if err != nil {
		return err
	} else if !replace {
		return os.ErrExist
	}
	return localfile.AtomicReplace(path, data, 0o600)
}

func (executor Executor) gitLine(ctx context.Context, root string, arguments ...string) (string, error) {
	git, err := processadapter.Resolve("git")
	if err != nil {
		return "", err
	}
	result, err := (processadapter.Runner{}).Run(ctx, processadapter.Request{Executable: git.Path, Arguments: arguments, Directory: root, Environment: processadapter.MinimalEnvironment(), MaxOutputBytes: 64 << 10, Timeout: 30 * time.Second})
	value := strings.TrimSpace(string(result.Stdout))
	if err != nil || result.ExitCode != 0 || value == "" || strings.ContainsAny(value, "\x00\r\n") {
		return "", errors.New("Git recovery query failed")
	}
	return value, nil
}

func nulPaths(data []byte) []string {
	result := []string{}
	for _, value := range strings.Split(string(data), "\x00") {
		if value != "" {
			result = append(result, filepath.ToSlash(value))
		}
	}
	return result
}

func (executor Executor) runProvider(ctx context.Context, root string, route domain.RouteDecision, prompt, session string, reviewer bool, scope []string, commands [][]string) (providerResult, error) {
	snapshots, _, err := state.LoadProviderSnapshots(executor.common)
	if err != nil {
		return providerResult{}, err
	}
	var snapshot domain.ProviderSnapshot
	for _, candidate := range snapshots {
		if candidate.ID == route.ProviderID {
			snapshot = candidate
			break
		}
	}
	switch snapshot.Kind {
	case domain.ProviderKindCodexAppServer:
		result, runErr := codexapp.Run(ctx, codexapp.Assignment{Executable: snapshot.Executable, Root: root, Model: route.ModelID, Effort: route.Effort, Prompt: prompt, SessionID: session, Reviewer: reviewer})
		return providerResult{SessionID: result.SessionID, Summary: result.Summary, Decision: result.Decision, Quota: result.FailureCode == "quota", Reset: result.QuotaReset}, runErr
	case domain.ProviderKindClaudeCLI:
		result, runErr := claudeadapter.RunSession(ctx, claudeadapter.SessionAssignment{Executable: snapshot.Executable, Root: root, Model: route.ModelID, Effort: route.Effort, Prompt: prompt, SessionID: session, Reviewer: reviewer})
		return providerResult{SessionID: result.SessionID, Summary: result.Summary, Decision: result.Decision, Quota: result.Quota, Reset: result.QuotaReset}, runErr
	case domain.ProviderKindOpenAIResponses, domain.ProviderKindAnthropic:
		provider, ok := configuredProvider(executor.configuration, route.ProviderID)
		if !ok {
			return providerResult{}, errors.New("gateway provider configuration is unavailable")
		}
		if !configuredModel(provider, route.ModelID) {
			model, verified := snapshotModel(snapshot, route.ModelID)
			if !verified {
				return providerResult{}, errors.New("gateway model is not bound to the verified provider snapshot")
			}
			provider.Models = append(provider.Models, model)
		}
		policy := executor.configuration.Tools
		policy.AllowedPaths = append([]string{}, scope...)
		policy.AllowedCommands = manifestCommands(commands)
		query := func(value string) ([]byte, error) {
			matches, queryErr := memory.New(memory.DefaultEmbedder()).Query(ctx, executor.common, value, 20)
			if queryErr != nil {
				return nil, queryErr
			}
			return json.Marshal(matches)
		}
		var broker toolbroker.Broker
		if reviewer {
			broker, err = toolbroker.NewReadOnly(root, policy, query)
		} else {
			broker, err = toolbroker.New(root, policy, query)
		}
		if err != nil {
			return providerResult{}, err
		}
		result, runErr := gateway.New().Run(ctx, gateway.Assignment{Provider: provider, Model: route.ModelID, Effort: route.Effort, Prompt: prompt, Reviewer: reviewer}, broker)
		providerResult := providerResult{Summary: result.Summary, Decision: result.Decision}
		var quota *gateway.QuotaError
		if errors.As(runErr, &quota) {
			providerResult.Quota, providerResult.Reset = true, quota.ResetAtUTC
		}
		return providerResult, runErr
	default:
		return providerResult{}, errors.New("selected provider kind is unsupported")
	}
}

func manifestCommands(commands [][]string) []orchestrationconfig.Command {
	result := make([]orchestrationconfig.Command, 0, len(commands))
	for index, argv := range commands {
		result = append(result, orchestrationconfig.Command{Name: fmt.Sprintf("verify-%02d", index+1), Argv: append([]string{}, argv...)})
	}
	return result
}

func configuredProvider(configuration orchestrationconfig.File, id string) (orchestrationconfig.Provider, bool) {
	for _, provider := range configuration.Providers {
		if provider.ID == id {
			return provider, true
		}
	}
	return orchestrationconfig.Provider{}, false
}

func configuredModel(provider orchestrationconfig.Provider, id string) bool {
	for _, model := range provider.Models {
		if model.ID == id {
			return true
		}
	}
	return false
}

func snapshotModel(snapshot domain.ProviderSnapshot, id string) (orchestrationconfig.Model, bool) {
	for _, model := range snapshot.Models {
		if model.ID != id || !model.Verified {
			continue
		}
		return orchestrationconfig.Model{
			ID: model.ID, Languages: append([]string{}, model.Languages...), ContextWindow: model.ContextWindow,
			SupportsTools: model.SupportsTools, SupportsEditing: model.SupportsEditing, SupportsResume: model.SupportsResume,
			Efforts: append([]domain.ReasoningEffort{}, model.Efforts...), CostClass: model.CostClass, LatencyClass: model.LatencyClass,
		}, true
	}
	return orchestrationconfig.Model{}, false
}

func (executor Executor) ref(ctx context.Context, branch string) (string, error) {
	git, err := processadapter.Resolve("git")
	if err != nil {
		return "", err
	}
	result, err := (processadapter.Runner{}).Run(ctx, processadapter.Request{Executable: git.Path, Arguments: []string{"show-ref", "--verify", "--hash", "refs/heads/" + branch}, Directory: executor.root, Environment: processadapter.MinimalEnvironment(), MaxOutputBytes: 64 << 10, Timeout: 30 * time.Second})
	value := strings.TrimSpace(string(result.Stdout))
	if err != nil || result.ExitCode != 0 || len(value) != 40 {
		return "", errors.New("crew target branch is unavailable")
	}
	return value, nil
}

func allPassed(checks []domain.CheckResult) bool {
	if len(checks) == 0 {
		return false
	}
	for _, check := range checks {
		if !check.Passed {
			return false
		}
	}
	return true
}

func routeForAttempt(task domain.TaskProfile, snapshots []domain.ProviderSnapshot, attempt int) domain.RouteDecision {
	decision := domain.Route(task, snapshots)
	if decision.ProviderID == "" || attempt <= 0 {
		return decision
	}
	qualified := make([]domain.RouteCandidate, 0, len(decision.Candidates))
	for _, candidate := range decision.Candidates {
		if candidate.Qualified {
			qualified = append(qualified, candidate)
		}
	}
	if len(qualified) == 0 {
		return decision
	}
	if attempt >= len(qualified) {
		attempt = len(qualified) - 1
	}
	selected := qualified[attempt]
	decision.ProviderID, decision.ModelID, decision.Effort = selected.ProviderID, selected.ModelID, selected.Effort
	decision.Fallbacks = decision.Fallbacks[:0]
	for index := attempt + 1; index < len(qualified); index++ {
		candidate := qualified[index]
		decision.Fallbacks = append(decision.Fallbacks, candidate.ProviderID+"/"+candidate.ModelID+"@"+string(candidate.Effort))
	}
	decision.Escalations = append(decision.Escalations, fmt.Sprintf("advanced to qualified route %d after prior failure", attempt+1))
	decision.Next = "start the escalated provider assignment"
	return decision
}

func sameRoute(left, right domain.RouteDecision) bool {
	return left.ProviderID == right.ProviderID && left.ModelID == right.ModelID && left.Effort == right.Effort
}

func protected(relative string) bool {
	value := strings.ToLower(filepath.ToSlash(relative))
	base := filepath.Base(value)
	return value == ".git" || strings.HasPrefix(value, ".git/") ||
		value == ".l7" || strings.HasPrefix(value, ".l7/") ||
		value == "agents.md" || value == "claude.md" ||
		strings.HasPrefix(value, ".github/workflows/") ||
		strings.Contains(base, "credential") ||
		strings.HasPrefix(base, ".env")
}
