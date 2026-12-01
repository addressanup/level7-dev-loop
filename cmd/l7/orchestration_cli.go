package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/cyber"
	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/discovery"
	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/gateway"
	gitadapter "github.com/addressanup/level7-dev-loop/internal/l7/adapter/git"
	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/localfile"
	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/memory"
	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/orchestrationconfig"
	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/state"
	"github.com/addressanup/level7-dev-loop/internal/l7/domain"
)

type orchestrationEnvelope struct {
	Schema  int    `json:"schema"`
	Outcome string `json:"outcome"`
	Code    string `json:"code"`
	Command string `json:"command"`
	State   string `json:"state"`
	Version string `json:"version"`
	Message string `json:"message"`
	Next    string `json:"next"`
	Data    any    `json:"data,omitempty"`
}

func runOrchestrationCommand(ctx context.Context, arguments []string, cwd string, input io.Reader, stdout, stderr io.Writer) (bool, int) {
	commandCandidate := ""
	for _, argument := range arguments {
		if argument != "--json" {
			commandCandidate = argument
			break
		}
	}
	if !orchestrationCommand(commandCandidate) {
		return false, 0
	}
	filtered, jsonOutput, err := orchestrationArguments(arguments)
	if err != nil {
		return true, writeOrchestration(stdout, stderr, jsonOutput, failedEnvelope("", "L7-ORCH-001", "invalid", err.Error(), "run l7 help"))
	}
	if len(filtered) == 0 {
		return false, 0
	}
	command := filtered[0]
	if command == "mcp" {
		if len(filtered) != 1 || jsonOutput {
			return true, writeOrchestration(stdout, stderr, false, failedEnvelope("mcp", "L7-MCP-001", "invalid", "mcp accepts no options", "invoke l7 mcp over stdio"))
		}
		if input == nil {
			return true, writeOrchestration(stdout, stderr, false, failedEnvelope("mcp", "L7-MCP-001", "invalid", "mcp requires stdio input", "invoke l7 mcp over stdio"))
		}
		return true, serveMCP(ctx, cwd, input, stdout, stderr)
	}
	if command == "crew" && len(filtered) > 1 && filtered[1] == "watch" {
		return true, runCrewWatch(ctx, filtered[2:], cwd, stdout, stderr, jsonOutput)
	}
	if command == "plugin" {
		return true, runPluginCommand(ctx, filtered[1:], input, stdout, stderr, jsonOutput)
	}
	envelope, runErr := executeOrchestration(ctx, command, filtered[1:], cwd)
	if runErr != nil {
		envelope = failedEnvelope(command, "L7-ORCH-002", "failed", runErr.Error(), nextForFailure(command))
	}
	return true, writeOrchestration(stdout, stderr, jsonOutput, envelope)
}

func orchestrationArguments(arguments []string) ([]string, bool, error) {
	if len(arguments) > maxArguments {
		return nil, false, errors.New("too many arguments")
	}
	filtered := make([]string, 0, len(arguments))
	jsonOutput := false
	for _, argument := range arguments {
		if len(argument) > maxArgumentBytes || strings.ContainsRune(argument, 0) {
			return nil, jsonOutput, errors.New("argument is invalid or exceeds its size limit")
		}
		if argument == "--json" {
			if jsonOutput {
				return nil, true, errors.New("duplicate --json flag")
			}
			jsonOutput = true
			continue
		}
		filtered = append(filtered, argument)
	}
	return filtered, jsonOutput, nil
}

func orchestrationCommand(command string) bool {
	switch command {
	case "onboard", "providers", "route", "sync", "cyber", "headless", "crew", "mcp", "plugin":
		return true
	default:
		return false
	}
}

func executeOrchestration(ctx context.Context, command string, arguments []string, cwd string) (orchestrationEnvelope, error) {
	gitClient, err := gitadapter.New("", gitadapter.DefaultMaxOutput, gitadapter.DefaultMaxPaths)
	if err != nil {
		return orchestrationEnvelope{}, err
	}
	location, err := gitClient.Locate(ctx, cwd)
	if err != nil {
		return orchestrationEnvelope{}, err
	}
	switch command {
	case "onboard":
		return onboardCommand(ctx, location, arguments)
	case "providers":
		return providersCommand(ctx, location, arguments)
	case "route":
		return routeCommand(location, arguments)
	case "sync":
		return syncCommand(ctx, location, arguments)
	case "cyber":
		return cyberCommand(ctx, location, arguments)
	case "headless":
		return orchestrationEnvelope{}, errors.New("l7 headless has been consolidated into l7 crew; run l7 crew plan and l7 crew start")
	case "crew":
		return crewCommand(ctx, location, arguments)
	default:
		return orchestrationEnvelope{}, errors.New("unknown orchestration command")
	}
}

func onboardCommand(ctx context.Context, location domain.RepositoryLocation, arguments []string) (orchestrationEnvelope, error) {
	if len(arguments) != 1 || (arguments[0] != "--status" && arguments[0] != "--apply") {
		return orchestrationEnvelope{}, errors.New("onboard requires exactly --status or --apply")
	}
	if arguments[0] == "--apply" {
		configuration, changed, err := orchestrationconfig.Apply(location.Root)
		if err != nil {
			return orchestrationEnvelope{}, err
		}
		message := "orchestration policy already enabled"
		if changed {
			message = "created or updated tracked .l7/orchestration.json"
		}
		return passEnvelope("onboard", "L7-ONBOARD-000", "applied", message, "run l7 providers probe", map[string]any{"configuration": configuration, "changed": changed, "repository": location}), nil
	}
	configuration, err := orchestrationconfig.Load(location.Root)
	configured := true
	if errors.Is(err, os.ErrNotExist) {
		configuration = orchestrationconfig.Default()
		configured = false
	} else if err != nil {
		return orchestrationEnvelope{}, err
	}
	providers := discovery.New().Discover(ctx, configuration)
	_, providerState, _ := state.LoadProviderSnapshots(location.CommonDir)
	_, memoryErr := memory.LoadGraph(location.CommonDir)
	foundation := assessFoundation(location.Root)
	next := "run l7 onboard --apply"
	stateName := "inspection-complete"
	if configured && configuration.Features.Orchestration {
		next = "run l7 providers probe"
		if providerState {
			next = "run l7 sync --incremental"
		}
	}
	if foundation.Present && !foundation.Complete {
		next = "complete foundation step " + foundation.FirstIncomplete + " via l7-greenfield before repository changes"
	}
	data := map[string]any{
		"repository": location, "configured": configured, "configuration": configuration,
		"providers": providers, "provider_snapshot": providerState, "memory_available": memoryErr == nil,
		"foundation":  foundation,
		"transitions": []string{"onboard", "providers probe", "sync", "brief", "implement", "verify", "independent review", "local merge", "release", "deploy"},
	}
	return passEnvelope("onboard", "L7-ONBOARD-000", stateName, "read-only project and host inspection completed", next, data), nil
}

func providersCommand(ctx context.Context, location domain.RepositoryLocation, arguments []string) (orchestrationEnvelope, error) {
	if len(arguments) != 1 || (arguments[0] != "list" && arguments[0] != "probe") {
		return orchestrationEnvelope{}, errors.New("providers requires list or probe")
	}
	configuration, err := requireOrchestration(location.Root)
	if err != nil {
		return orchestrationEnvelope{}, err
	}
	discoverer := discovery.New()
	snapshots := discoverer.Discover(ctx, configuration)
	if arguments[0] == "probe" {
		for index, snapshot := range snapshots {
			switch snapshot.Kind {
			case domain.ProviderKindClaudeCLI:
				snapshots[index] = discoverer.ProbeClaude(ctx, snapshot, location.Root)
			case domain.ProviderKindOpenAIResponses, domain.ProviderKindAnthropic:
				for _, provider := range configuration.Providers {
					if provider.ID == snapshot.ID {
						snapshots[index] = gateway.New().Probe(ctx, provider)
						break
					}
				}
			}
		}
		if err := state.SaveProviderSnapshots(location.CommonDir, snapshots); err != nil {
			return orchestrationEnvelope{}, err
		}
		return passEnvelope("providers probe", "L7-PROVIDER-000", "probed", "explicit provider and configured gateway probes completed", "run l7 route explain", snapshots), nil
	}
	if saved, found, loadErr := state.LoadProviderSnapshots(location.CommonDir); loadErr == nil && found {
		snapshots = saved
	}
	return passEnvelope("providers list", "L7-PROVIDER-000", "listed", "provider capabilities listed without gateway traffic", "run l7 providers probe to refresh verified capabilities", snapshots), nil
}

func routeCommand(location domain.RepositoryLocation, arguments []string) (orchestrationEnvelope, error) {
	if len(arguments) == 0 || arguments[0] != "explain" {
		return orchestrationEnvelope{}, errors.New("route requires explain")
	}
	task := domain.TaskProfile{Schema: domain.OrchestrationSchema, ID: "interactive-task", Summary: "interactive Level 7 task", Complexity: domain.ComplexityC2, RiskTier: domain.TierProduct, NeedsTools: true, NeedsEditing: true}
	seen := map[string]bool{}
	for index := 1; index < len(arguments); index++ {
		flag := arguments[index]
		if flag == "--tools" || flag == "--no-tools" || flag == "--edit" || flag == "--no-edit" || flag == "--resume" || flag == "--review" {
			if seen[flag] {
				return orchestrationEnvelope{}, fmt.Errorf("duplicate %s", flag)
			}
			seen[flag] = true
			switch flag {
			case "--tools":
				if seen["--no-tools"] {
					return orchestrationEnvelope{}, errors.New("conflicting --tools and --no-tools")
				}
				task.NeedsTools = true
			case "--no-tools":
				if seen["--tools"] {
					return orchestrationEnvelope{}, errors.New("conflicting --tools and --no-tools")
				}
				task.NeedsTools = false
			case "--edit":
				if seen["--no-edit"] {
					return orchestrationEnvelope{}, errors.New("conflicting --edit and --no-edit")
				}
				task.NeedsEditing = true
			case "--no-edit":
				if seen["--edit"] {
					return orchestrationEnvelope{}, errors.New("conflicting --edit and --no-edit")
				}
				task.NeedsEditing = false
			case "--resume":
				task.NeedsResume = true
			case "--review":
				task.IndependentReview = true
			}
			continue
		}
		repeatable := flag == "--language" || flag == "--work-kind"
		if index+1 >= len(arguments) || (!repeatable && seen[flag]) {
			return orchestrationEnvelope{}, fmt.Errorf("route option %s is missing or duplicated", flag)
		}
		if !repeatable {
			seen[flag] = true
		}
		value := arguments[index+1]
		index++
		switch flag {
		case "--task":
			task.ID, task.Summary = value, value
		case "--complexity":
			task.Complexity = domain.Complexity(strings.ToUpper(value))
		case "--risk":
			tier, parseErr := strconv.Atoi(value)
			if parseErr != nil {
				return orchestrationEnvelope{}, errors.New("risk must be 1, 2, or 3")
			}
			task.RiskTier = domain.RiskTier(tier)
		case "--context":
			count, parseErr := strconv.Atoi(value)
			if parseErr != nil || count < 0 {
				return orchestrationEnvelope{}, errors.New("context must be a non-negative token count")
			}
			task.ContextTokens = count
		case "--language":
			task.Languages = append(task.Languages, value)
		case "--work-kind":
			task.WorkKinds = append(task.WorkKinds, value)
		case "--prior-failures":
			count, parseErr := strconv.Atoi(value)
			if parseErr != nil || count < 0 {
				return orchestrationEnvelope{}, errors.New("prior failures must be a non-negative count")
			}
			task.PriorFailures = count
		case "--implementer-provider":
			task.ImplementerProvider = value
		case "--implementer-model":
			task.ImplementerModel = value
		default:
			return orchestrationEnvelope{}, fmt.Errorf("unknown route option %s", flag)
		}
	}
	if task.ID == "" || len(task.ID) > 128 || !task.Complexity.Valid() || !task.RiskTier.Valid() {
		return orchestrationEnvelope{}, errors.New("route task profile is invalid")
	}
	snapshots, found, err := state.LoadProviderSnapshots(location.CommonDir)
	if err != nil || !found {
		return orchestrationEnvelope{}, errors.New("verified provider snapshot is unavailable; run l7 providers probe")
	}
	decision := domain.Route(task, snapshots)
	decision.DecisionUTC = time.Now().UTC().Format(time.RFC3339)
	if err := state.SaveRouteDecision(location.CommonDir, decision); err != nil {
		return orchestrationEnvelope{}, err
	}
	outcome, stateName, message := "PASS", "selected", "qualified model and effort selected"
	if decision.ProviderID == "" {
		outcome, stateName, message = "BLOCKED", "unroutable", "no authenticated verified model satisfies the task profile"
	}
	envelope := passEnvelope("route explain", "L7-ROUTE-000", stateName, message, decision.Next, map[string]any{"task": task, "decision": decision})
	envelope.Outcome = outcome
	return envelope, nil
}

func syncCommand(ctx context.Context, location domain.RepositoryLocation, arguments []string) (orchestrationEnvelope, error) {
	if len(arguments) == 0 {
		return orchestrationEnvelope{}, errors.New("sync requires --incremental, --rebuild, or --query <text>")
	}
	configuration, err := requireOrchestration(location.Root)
	if err != nil {
		return orchestrationEnvelope{}, err
	}
	if !configuration.Features.Sync {
		return orchestrationEnvelope{}, errors.New("Sync is default OFF; enable it with l7 onboard --apply")
	}
	adapter := memory.New(memory.DefaultEmbedder())
	if arguments[0] == "--query" {
		if len(arguments) != 2 {
			return orchestrationEnvelope{}, errors.New("sync --query requires one bounded query")
		}
		matches, queryErr := adapter.Query(ctx, location.CommonDir, arguments[1], 20)
		if queryErr != nil {
			return orchestrationEnvelope{}, queryErr
		}
		return passEnvelope("sync --query", "L7-SYNC-000", "queried", "hybrid private memory query completed", "use the returned node IDs as bounded context", matches), nil
	}
	if len(arguments) != 1 || (arguments[0] != "--incremental" && arguments[0] != "--rebuild") {
		return orchestrationEnvelope{}, errors.New("sync requires exactly --incremental or --rebuild")
	}
	graph, syncErr := adapter.SyncWithOptions(ctx, location.Root, location.CommonDir, configuration.Memory, memory.SyncOptions{Rebuild: arguments[0] == "--rebuild"})
	if syncErr != nil {
		return orchestrationEnvelope{}, syncErr
	}
	return passEnvelope("sync "+arguments[0], "L7-SYNC-000", "synchronized", "Git-bound codebase memory graph and indexes synchronized", graph.Next, graph), nil
}

func cyberCommand(ctx context.Context, location domain.RepositoryLocation, arguments []string) (orchestrationEnvelope, error) {
	configuration, err := requireOrchestration(location.Root)
	if err != nil {
		return orchestrationEnvelope{}, err
	}
	if len(arguments) > 0 && arguments[0] == "remediate" {
		if len(arguments) != 3 || arguments[1] != "--report" {
			return orchestrationEnvelope{}, errors.New("cyber remediate requires --report <id>")
		}
		report, loadErr := cyber.LoadReport(location.CommonDir, arguments[2])
		if loadErr != nil {
			return orchestrationEnvelope{}, loadErr
		}
		brief, briefErr := cyber.RemediationBrief(report)
		if briefErr != nil {
			return orchestrationEnvelope{}, briefErr
		}
		path := filepath.Join(location.Root, "docs", "artifacts", "changes", report.ID+"-remediation.md")
		if err := localfile.EnsureDirectory(filepath.Dir(path), 0o755); err != nil {
			return orchestrationEnvelope{}, err
		}
		if err := localfile.AtomicCreate(path, []byte(brief), 0o644); err != nil {
			return orchestrationEnvelope{}, err
		}
		return passEnvelope("cyber remediate", "L7-CYBER-000", "brief-created", "separate Tier 3 remediation brief created; no source code was modified", "obtain fresh named owner approval before remediation", map[string]string{"report_id": report.ID, "brief": path}), nil
	}
	active := false
	export := ""
	for index := 0; index < len(arguments); index++ {
		switch arguments[index] {
		case "--active":
			if active {
				return orchestrationEnvelope{}, errors.New("duplicate --active")
			}
			active = true
		case "--export":
			if export != "" || index+1 >= len(arguments) {
				return orchestrationEnvelope{}, errors.New("--export requires markdown or json")
			}
			export = arguments[index+1]
			index++
			if export != "markdown" && export != "json" {
				return orchestrationEnvelope{}, errors.New("--export requires markdown or json")
			}
		default:
			return orchestrationEnvelope{}, fmt.Errorf("unknown cyber option %s", arguments[index])
		}
	}
	report, auditErr := cyber.New().Audit(ctx, location.Root, location.CommonDir, configuration, active)
	if auditErr != nil {
		return orchestrationEnvelope{}, auditErr
	}
	data := any(report)
	if export == "markdown" {
		data = map[string]string{"format": "markdown", "report": cyber.ExportMarkdown(report)}
	} else if export == "json" {
		redacted, exportErr := cyber.ExportJSON(report)
		if exportErr != nil {
			return orchestrationEnvelope{}, exportErr
		}
		data = json.RawMessage(redacted)
	}
	return passEnvelope("cyber", "L7-CYBER-000", report.Mode, "Cyber audit completed without remediation mutation", report.Next, data), nil
}

func requireOrchestration(root string) (orchestrationconfig.File, error) {
	configuration, err := orchestrationconfig.Load(root)
	if errors.Is(err, os.ErrNotExist) {
		return configuration, errors.New("orchestration policy is absent; run l7 onboard --apply")
	}
	if err != nil {
		return configuration, err
	}
	if !configuration.Features.Orchestration {
		return configuration, errors.New("orchestration is default OFF; run l7 onboard --apply")
	}
	return configuration, nil
}

func passEnvelope(command, code, stateName, message, next string, data any) orchestrationEnvelope {
	return orchestrationEnvelope{Schema: domain.OrchestrationSchema, Outcome: "PASS", Code: code, Command: command, State: stateName, Version: version, Message: message, Next: next, Data: data}
}

func failedEnvelope(command, code, stateName, message, next string) orchestrationEnvelope {
	return orchestrationEnvelope{Schema: domain.OrchestrationSchema, Outcome: "FAILED", Code: code, Command: command, State: stateName, Version: version, Message: message, Next: next}
}

func nextForFailure(command string) string {
	switch command {
	case "onboard":
		return "repair Git or orchestration policy, then run l7 onboard --status"
	case "providers":
		return "run l7 onboard --status and repair the provider diagnostic"
	case "route":
		return "run l7 providers probe before retrying route explanation"
	case "sync":
		return "repair private memory state or run l7 sync --rebuild"
	case "cyber":
		return "repair the reported isolation or policy blocker and retry"
	case "headless":
		return "run l7 crew plan --objective <file.md>"
	case "crew":
		return "run l7 crew status; crew state and worktrees are preserved"
	case "plugin":
		return "run l7 plugin status; installed versions are preserved"
	default:
		return "run l7 help"
	}
}

func writeOrchestration(stdout, stderr io.Writer, jsonOutput bool, envelope orchestrationEnvelope) int {
	data, err := json.Marshal(envelope)
	if err != nil {
		fmt.Fprintln(stderr, "FAILED code=L7-ORCH-003 message=render-failed")
		return 1
	}
	if !jsonOutput {
		fmt.Fprintf(stdout, "%s code=%q command=%q state=%q version=%q message=%q next=%q\n", envelope.Outcome, envelope.Code, envelope.Command, envelope.State, envelope.Version, envelope.Message, envelope.Next)
		if envelope.Data != nil {
			payload, marshalErr := json.MarshalIndent(envelope.Data, "", "  ")
			if marshalErr != nil {
				fmt.Fprintln(stderr, "FAILED code=L7-ORCH-003 message=render-failed")
				return 1
			}
			_, _ = fmt.Fprintf(stdout, "data=%s\n", payload)
		}
	} else {
		data = append(data, '\n')
		if written, writeErr := stdout.Write(data); writeErr != nil || written != len(data) {
			fmt.Fprintln(stderr, "FAILED code=L7-ORCH-003 message=write-failed")
			return 1
		}
	}
	switch envelope.Outcome {
	case "PASS":
		return 0
	case "BLOCKED":
		return 2
	default:
		return 1
	}
}
