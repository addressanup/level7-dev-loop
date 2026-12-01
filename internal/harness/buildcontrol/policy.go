package main

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
)

type controllerOptions struct {
	Root            string
	BaseRef         string
	HeadRef         string
	ChangeID        string
	Tier            riskTier
	Assurance       assuranceMode
	TierOneScope    []string
	RequireReady    bool
	VerifiedRef     string
	ReviewRef       string
	AuditRequestRef string
	ReadyRef        string
}

type workflowSignals struct {
	verified     string
	reviewed     string
	auditRequest string
	ready        string
}

type controllerReport struct {
	Tier      riskTier
	Assurance assuranceMode
	ChangeID  string
	Base      string
	Head      string
	Tree      string
	State     workflowState
	Next      string
	PathCount int
}

func (report controllerReport) String() string {
	return fmt.Sprintf("PASS rule=BCTL-000 version=%s tier=%s assurance=%s change=%s base=%s head=%s tree=%s state=%s changed=%d next=%q",
		buildControlVersion, report.Tier, report.Assurance, report.ChangeID, report.Base, report.Head, report.Tree, report.State, report.PathCount, report.Next)
}

var protectedExact = map[string]bool{
	".agents/plugins/marketplace.json": true,
	".claude-plugin/marketplace.json":  true,
	".claude-plugin/plugin.json":       true,
	".codex-plugin/plugin.json":        true,
	".go-version":                      true,
	"AGENTS.md":                        true,
	"Makefile":                         true,
	"go.mod":                           true,
	"go.sum":                           true,
	"marketplace.json":                 true,
	"plugin.json":                      true,
	"references/WORKFLOW.md":           true,
	"scripts/l7-bootstrap.sh":          true,
}

var protectedPrefixes = []string{
	".github/workflows/",
	"cmd/l7pack/",
	"deploy/",
	"distribution/",
	"migrations/",
	"db/migrations/",
	"harness/",
	"internal/auth/",
	"internal/authorization/",
	"internal/harness/buildcontrol/",
	"internal/harness/distribution/",
	"internal/harness/outcomeeval/",
	"internal/harness/v1candidate/",
	"internal/security/",
	"plugins/",
	"scripts/harness/",
	"skills/",
}

func runController(options controllerOptions) (controllerReport, []finding) {
	if options.Assurance == "" {
		options.Assurance = assuranceSolo
	}
	repository := gitRepository{root: options.Root}
	head, err := repository.resolve(options.HeadRef)
	if err != nil {
		return controllerReport{}, []finding{newFinding("GIT-001", options.HeadRef, err.Error(), "provide a valid candidate Git commit")}
	}
	tree, err := repository.tree(head)
	if err != nil {
		return controllerReport{}, []finding{newFinding("GIT-002", head, err.Error(), "restore the candidate Git tree")}
	}

	var brief changeBrief
	var briefCommit string
	var briefFindings []finding
	if options.Tier != tierRoutine {
		brief, briefCommit, briefFindings = discoverBrief(repository, head, options.BaseRef, options.ChangeID)
	}
	findings := appendFindings(nil, briefFindings...)
	tier := options.Tier
	baseRef := options.BaseRef
	scope := append([]string(nil), options.TierOneScope...)
	changeID := options.ChangeID
	if brief.Path != "" {
		tier, baseRef, scope, changeID = brief.Tier, brief.BaseCommit, brief.Scope, brief.ID
		if options.Tier != 0 && options.Tier != brief.Tier {
			findings = appendFindings(findings, newFinding("RISK-001", changeID, "explicit risk tier conflicts with the change brief", "use the brief tier or elevate it"))
		}
		if options.BaseRef != "" {
			requestedBase, resolveErr := repository.resolve(options.BaseRef)
			if resolveErr != nil || requestedBase != brief.BaseCommit {
				findings = appendFindings(findings, newFinding("GIT-003", options.BaseRef, "base revision conflicts with the change brief", "evaluate the exact declared base commit"))
			}
		}
	}
	if tier < tierRoutine || tier > tierHighRisk {
		findings = appendFindings(findings, newFinding("RISK-002", changeID, "risk tier is not declared", "declare Tier 1 explicitly or add one Tier 2/3 brief"))
	}
	if !options.Assurance.valid() {
		findings = appendFindings(findings, newFinding("ASSURANCE-001", string(options.Assurance), "assurance mode must be solo or team", "use the solo default or explicitly configure team assurance"))
	}
	if tier == tierRoutine && brief.Path != "" {
		findings = appendFindings(findings, newFinding("ART-001", brief.Path, "Tier 1 must not create a governance artifact", "remove the artifact or elevate the change"))
	}
	if tier > tierRoutine && brief.Path == "" {
		findings = appendFindings(findings, newFinding("ART-002", changeID, "Tier 2/3 requires exactly one change brief", "add docs/artifacts/changes/<change-id>.md"))
	}
	if baseRef == "" {
		findings = appendFindings(findings, newFinding("GIT-004", changeID, "base Git revision is missing", "declare the exact base commit"))
		return controllerReport{}, findings
	}
	base, err := repository.resolve(baseRef)
	if err != nil {
		findings = appendFindings(findings, newFinding("GIT-004", baseRef, err.Error(), "declare a valid base Git commit"))
		return controllerReport{}, findings
	}
	if !repository.isAncestor(base, head) {
		findings = appendFindings(findings, newFinding("GIT-005", base, "declared base is not an ancestor of the candidate", "use the actual change base"))
	}
	changes, err := repository.changed(base, head)
	if err != nil {
		findings = appendFindings(findings, newFinding("GIT-006", changeID, err.Error(), "restore a readable Git change set"))
		return controllerReport{}, findings
	}
	if tier == tierRoutine && len(scope) == 0 {
		findings = appendFindings(findings, newFinding("SCOPE-001", changeID, "Tier 1 scope is missing", "pass a concise comma-separated scope"))
	}
	findings = appendFindings(findings, validateScopeAndRisk(tier, scope, changes)...)
	findings = appendFindings(findings, validateArtifactBudget(tier, options.Assurance, brief, changes)...)

	signals, signalFindings := resolveSignals(repository, options)
	findings = appendFindings(findings, signalFindings...)
	state, stateFindings := evaluateState(repository, head, tree, tier, options.Assurance, brief, briefCommit, changes, signals)
	findings = appendFindings(findings, stateFindings...)
	_, next, ok := nextState(tier, options.Assurance, state)
	if !ok {
		findings = appendFindings(findings, newFinding("STATE-001", string(state), "controller produced an invalid state", "restore an executable workflow state"))
	}
	if options.RequireReady && state != stateReady {
		findings = appendFindings(findings, newFinding("STATE-002", string(state), "change is not ready to merge", next))
	}
	if len(findings) != 0 {
		return controllerReport{}, findings
	}
	return controllerReport{Tier: tier, Assurance: options.Assurance, ChangeID: changeID, Base: base, Head: head, Tree: tree, State: state, Next: next, PathCount: len(changes)}, nil
}

func resolveSignals(repository gitRepository, options controllerOptions) (workflowSignals, []finding) {
	values := []struct {
		name   string
		value  string
		target *string
	}{
		{"verified", options.VerifiedRef, nil},
		{"reviewed", options.ReviewRef, nil},
		{"audit-request", options.AuditRequestRef, nil},
		{"ready", options.ReadyRef, nil},
	}
	var signals workflowSignals
	values[0].target = &signals.verified
	values[1].target = &signals.reviewed
	values[2].target = &signals.auditRequest
	values[3].target = &signals.ready
	var findings []finding
	for _, value := range values {
		if value.value == "" {
			continue
		}
		resolved, err := repository.resolve(value.value)
		if err != nil {
			findings = appendFindings(findings, newFinding("STATE-003", value.name, "workflow signal does not name a Git commit", "bind the signal to the exact candidate commit"))
			continue
		}
		*value.target = resolved
	}
	return signals, findings
}

func discoverBrief(repository gitRepository, head, baseRef, requestedID string) (changeBrief, string, []finding) {
	paths, err := repository.list(head, "docs/artifacts/changes")
	if err != nil {
		return changeBrief{}, "", []finding{newFinding("BRIEF-010", "docs/artifacts/changes", err.Error(), "restore readable change briefs")}
	}
	order, err := repository.briefCommitOrder(head)
	if err != nil {
		return changeBrief{}, "", []finding{newFinding("BRIEF-010", "docs/artifacts/changes", err.Error(), "restore readable change brief history")}
	}
	resolvedBase := ""
	if baseRef != "" && requestedID == "" {
		if resolved, resolveErr := repository.resolve(baseRef); resolveErr == nil {
			resolvedBase = resolved
		}
	}
	type candidate struct {
		brief  changeBrief
		commit string
		rank   int
	}
	var candidates []candidate
	var findings []finding
	for _, relative := range paths {
		if !strings.HasSuffix(relative, ".md") || strings.HasSuffix(relative, "-verification.md") || strings.HasSuffix(relative, "-audit.md") {
			continue
		}
		data, showErr := repository.show(head, relative)
		if showErr != nil {
			findings = appendFindings(findings, newFinding("BRIEF-011", relative, showErr.Error(), "restore the brief Git blob"))
			continue
		}
		brief, parseFindings := parseBrief(relative, data)
		if requestedID != "" && brief.ID != requestedID {
			continue
		}
		commit, commitErr := repository.additionCommit(head, relative)
		if commitErr != nil {
			findings = appendFindings(findings, newFinding("BRIEF-012", relative, commitErr.Error(), "retain the brief in Git history"))
			continue
		}
		if resolvedBase != "" && repository.isAncestor(commit, resolvedBase) {
			continue
		}
		if repository.isAncestor(brief.BaseCommit, head) && repository.isAncestor(commit, head) {
			findings = appendFindings(findings, parseFindings...)
			rank, found := order[commit]
			if !found {
				rank = len(order) + 1
			}
			candidates = append(candidates, candidate{brief: brief, commit: commit, rank: rank})
		}
	}
	if len(candidates) == 0 {
		return changeBrief{}, "", findings
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].rank != candidates[j].rank {
			return candidates[i].rank > candidates[j].rank
		}
		return candidates[i].brief.Path < candidates[j].brief.Path
	})
	selected := candidates[len(candidates)-1]
	return selected.brief, selected.commit, findings
}

func validateScopeAndRisk(tier riskTier, scope []string, changes []changedPath) []finding {
	var findings []finding
	for _, change := range changes {
		if !scopeContains(scope, change.Path) {
			findings = appendFindings(findings, newFinding("SCOPE-002", change.Path, "changed path is outside declared scope", "remove the path or explicitly revise the change scope"))
		}
		if isProtected(change.Path) && tier != tierHighRisk {
			findings = appendFindings(findings, newFinding("RISK-003", change.Path, "protected control change requires Tier 3", "elevate the risk tier and apply the configured assurance mode"))
		}
	}
	return findings
}

func isProtected(relative string) bool {
	if protectedExact[relative] {
		return true
	}
	for _, prefix := range protectedPrefixes {
		if strings.HasPrefix(relative, prefix) {
			return true
		}
	}
	return false
}

func validateArtifactBudget(tier riskTier, assurance assuranceMode, brief changeBrief, changes []changedPath) []finding {
	var artifacts []string
	for _, change := range changes {
		if strings.HasPrefix(change.Path, "docs/artifacts/") {
			artifacts = append(artifacts, change.Path)
		}
	}
	allowed := map[string]bool{}
	if brief.Path != "" {
		allowed[brief.Path] = true
		if tier == tierHighRisk && assurance == assuranceTeam {
			allowed["docs/artifacts/changes/"+brief.ID+"-verification.md"] = true
			allowed["docs/artifacts/changes/"+brief.ID+"-audit.md"] = true
		}
	}
	var findings []finding
	for _, relative := range artifacts {
		if !allowed[relative] {
			findings = appendFindings(findings, newFinding("ART-003", relative, "governance artifact is outside the tier budget", "keep evidence in Git, CI, tests, or the permitted records"))
		}
	}
	limit := 0
	if tier == tierProduct {
		limit = 1
	} else if tier == tierHighRisk && assurance == assuranceTeam {
		limit = 3
	} else if tier == tierHighRisk {
		limit = 1
	}
	if len(artifacts) > limit {
		findings = appendFindings(findings, newFinding("ART-004", brief.ID, fmt.Sprintf("change has %d governance artifacts; tier limit is %d", len(artifacts), limit), "remove redundant governance files"))
	}
	return findings
}

func evaluateState(repository gitRepository, head, tree string, tier riskTier, assurance assuranceMode, brief changeBrief, briefCommit string, changes []changedPath, signals workflowSignals) (workflowState, []finding) {
	implementation := 0
	verificationPath := ""
	auditPath := ""
	if brief.ID != "" {
		verificationPath = "docs/artifacts/changes/" + brief.ID + "-verification.md"
		auditPath = "docs/artifacts/changes/" + brief.ID + "-audit.md"
	}
	present := make(map[string]bool)
	for _, change := range changes {
		present[change.Path] = change.Status != "D"
		if change.Path != brief.Path && change.Path != verificationPath && change.Path != auditPath {
			implementation++
		}
	}
	if tier != tierHighRisk || assurance == assuranceSolo {
		if implementation == 0 {
			return statePlanned, nil
		}
		if signals.verified != head {
			return stateBuilding, nil
		}
		if signals.reviewed != head {
			return stateVerified, nil
		}
		if signals.ready == head {
			return stateReady, nil
		}
		return stateReviewed, nil
	}

	approval, approvalFindings := loadApproval(repository, head, brief, briefCommit)
	if len(approvalFindings) != 0 {
		return stateAwaitingOwnerApproval, approvalFindings
	}
	if approval.Actor == approval.Implementer {
		return stateAwaitingOwnerApproval, []finding{newFinding("AUTH-003", approval.Actor, "accountable-owner approval is self-issued by the implementer", "obtain an explicit decision from a distinct accountable owner")}
	}
	if implementation == 0 {
		return stateBuilding, nil
	}
	if !present[verificationPath] {
		return stateBuilding, nil
	}
	_, verificationCommit, verificationFindings := validateVerification(repository, head, verificationPath, auditPath, brief.ID)
	if len(verificationFindings) != 0 {
		return stateBuilding, verificationFindings
	}
	if !present[auditPath] {
		if signals.auditRequest == verificationCommit {
			return stateAwaitingIndependentAudit, nil
		}
		return stateVerified, nil
	}
	auditData, auditReadErr := repository.show(head, auditPath)
	if auditReadErr == nil {
		stale := parseEvidence(auditData)
		if stale.Result == "NO_GO" && stale.CandidateCommit != verificationCommit {
			if signals.auditRequest == verificationCommit {
				return stateAwaitingIndependentAudit, nil
			}
			return stateVerified, nil
		}
	}
	decision, auditFindings := validateAudit(repository, head, tree, auditPath, brief, approval, verificationCommit)
	if len(auditFindings) != 0 {
		return stateAwaitingIndependentAudit, auditFindings
	}
	if decision == "NO_GO" {
		return stateBuilding, nil
	}
	if signals.ready == head {
		return stateReady, nil
	}
	return stateReviewed, nil
}

func loadApproval(repository gitRepository, head string, brief changeBrief, briefCommit string) (approvalEnvelope, []finding) {
	commonDir, err := repository.commonDir()
	if err != nil {
		return approvalEnvelope{}, []finding{newFinding("AUTH-001", brief.ID, err.Error(), "restore access to external approval context")}
	}
	name := authorityPath(commonDir, "approvals", brief.ID)
	data, findings := readBounded(name)
	if len(findings) != 0 {
		return approvalEnvelope{}, []finding{newFinding("AUTH-001", brief.ID, "external accountable-owner approval is absent", "record explicit approval outside candidate-controlled repository text")}
	}
	var approval approvalEnvelope
	if decodeFindings := decodeStrictJSON(name, data, &approval); len(decodeFindings) != 0 {
		return approvalEnvelope{}, decodeFindings
	}
	if approval.Schema != 1 || approval.ChangeID != brief.ID || approval.BriefCommit != briefCommit || approval.Actor == "" || approval.Implementer == "" || (approval.Source != "active-user-interaction" && approval.Source != "trusted-ci") {
		return approvalEnvelope{}, []finding{newFinding("AUTH-002", brief.ID, "approval identity, source, or brief binding is invalid", "obtain fresh external approval for the exact brief commit")}
	}
	approvedBrief, approvedErr := repository.show(briefCommit, brief.Path)
	currentBrief, currentErr := repository.show(head, brief.Path)
	if approvedErr != nil || currentErr != nil || !bytes.Equal(approvedBrief, currentBrief) {
		return approvalEnvelope{}, []finding{newFinding("AUTH-004", brief.Path, "approved brief bytes changed after approval", "restore the approved brief or obtain fresh external approval")}
	}
	plannedChanges, planErr := repository.changed(brief.BaseCommit, briefCommit)
	if planErr != nil {
		return approvalEnvelope{}, []finding{newFinding("AUTH-005", brief.ID, planErr.Error(), "restore a readable planning commit")}
	}
	for _, change := range plannedChanges {
		if change.Path != brief.Path {
			return approvalEnvelope{}, []finding{newFinding("AUTH-005", change.Path, "Tier 3 implementation predates the approved planning boundary", "commit the brief before implementing protected work")}
		}
	}
	return approval, nil
}

func validateVerification(repository gitRepository, head, verificationPath, auditPath, changeID string) (evidenceRecord, string, []finding) {
	data, err := repository.show(head, verificationPath)
	if err != nil {
		return evidenceRecord{}, "", []finding{newFinding("VERIFY-001", verificationPath, err.Error(), "restore the verification record")}
	}
	record := parseEvidence(data)
	candidate, err := repository.resolve(record.CandidateCommit)
	if err != nil || record.ChangeID != changeID || record.Result != "PASS" {
		return record, "", []finding{newFinding("VERIFY-002", verificationPath, "verification record has an invalid change, candidate, or result", "bind PASS evidence to the exact implementation commit")}
	}
	candidateTree, treeErr := repository.tree(candidate)
	if treeErr != nil || candidateTree != record.CandidateTree {
		return record, "", []finding{newFinding("VERIFY-003", verificationPath, "verification tree does not match Git", "use the Git-derived candidate tree")}
	}
	verificationCommit, err := repository.additionCommit(head, verificationPath)
	if err != nil || !repository.isAncestor(candidate, verificationCommit) {
		return record, "", []finding{newFinding("VERIFY-004", verificationPath, "verification record is not a successor of its candidate", "record verification after testing the candidate")}
	}
	postChanges, err := repository.changed(candidate, head)
	if err != nil {
		return record, "", []finding{newFinding("VERIFY-005", verificationPath, err.Error(), "restore a readable verification lineage")}
	}
	for _, change := range postChanges {
		if change.Path != verificationPath && change.Path != auditPath {
			return record, "", []finding{newFinding("VERIFY-006", change.Path, "implementation changed after verification", "rerun verification against the new candidate")}
		}
	}
	return record, verificationCommit, nil
}

func validateAudit(repository gitRepository, head, headTree, auditPath string, brief changeBrief, approval approvalEnvelope, verificationCommit string) (string, []finding) {
	data, err := repository.show(head, auditPath)
	if err != nil {
		return "", []finding{newFinding("AUDIT-001", auditPath, err.Error(), "restore the independent audit record")}
	}
	record := parseEvidence(data)
	if record.ChangeID != brief.ID || record.CandidateCommit != verificationCommit || (record.Result != "GO" && record.Result != "NO_GO") {
		return "", []finding{newFinding("AUDIT-002", auditPath, "audit decision is not bound to the verified candidate", "obtain a fresh independent read-only audit")}
	}
	verifiedTree, treeErr := repository.tree(verificationCommit)
	if treeErr != nil || record.CandidateTree != verifiedTree {
		return "", []finding{newFinding("AUDIT-003", auditPath, "audit tree does not match the verified Git candidate", "bind the audit to the exact Git tree")}
	}
	commonDir, commonErr := repository.commonDir()
	if commonErr != nil {
		return "", []finding{newFinding("AUDIT-004", brief.ID, commonErr.Error(), "restore external audit authority")}
	}
	name := authorityPath(commonDir, "audits", brief.ID)
	envelopeData, envelopeFindings := readBounded(name)
	if len(envelopeFindings) != 0 {
		return "", []finding{newFinding("AUDIT-004", brief.ID, "external independent-audit authority is absent", "provide a trusted audit envelope outside repository prose")}
	}
	var envelope auditEnvelope
	if decodeFindings := decodeStrictJSON(name, envelopeData, &envelope); len(decodeFindings) != 0 {
		return "", decodeFindings
	}
	if envelope.Schema != 1 || envelope.ChangeID != brief.ID || envelope.CandidateCommit != verificationCommit || envelope.AuditCommit != head || envelope.Actor == "" || envelope.Actor == approval.Actor || envelope.Actor == approval.Implementer || envelope.Actor != record.Reviewer || (envelope.Source != "independent-agent" && envelope.Source != "trusted-ci") {
		return "", []finding{newFinding("AUDIT-005", brief.ID, "audit identity, independence, source, or Git binding is invalid", "obtain a separate audit bound to the verified candidate and audit commit")}
	}
	auditChanges, auditDiffErr := repository.changed(verificationCommit, head)
	if auditDiffErr != nil {
		return "", []finding{newFinding("AUDIT-007", auditPath, auditDiffErr.Error(), "restore a readable audit-only successor")}
	}
	for _, change := range auditChanges {
		if change.Path != auditPath {
			return "", []finding{newFinding("AUDIT-007", change.Path, "verified candidate changed while adding the audit", "rerun verification and audit for the new candidate")}
		}
	}
	if tree, treeErr := repository.tree(head); treeErr != nil || tree != headTree {
		return "", []finding{newFinding("AUDIT-006", head, "audit successor tree changed during evaluation", "retry from a stable Git candidate")}
	}
	return record.Result, nil
}
