// Package cyber performs read-only security analysis and isolated active confirmation.
package cyber

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/localfile"
	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/orchestrationconfig"
	processadapter "github.com/addressanup/level7-dev-loop/internal/l7/adapter/process"
	"github.com/addressanup/level7-dev-loop/internal/l7/domain"
)

const maxReportBytes = 32 << 20

type Adapter struct {
	resolve func(string) (processadapter.Executable, error)
	run     func(context.Context, processadapter.Request) (processadapter.Result, error)
	now     func() time.Time
}

func New() Adapter {
	return NewWith(processadapter.Resolve, (processadapter.Runner{}).Run, time.Now)
}

func NewWith(resolve func(string) (processadapter.Executable, error), run func(context.Context, processadapter.Request) (processadapter.Result, error), now func() time.Time) Adapter {
	if resolve == nil {
		resolve = processadapter.Resolve
	}
	if run == nil {
		run = (processadapter.Runner{}).Run
	}
	if now == nil {
		now = time.Now
	}
	return Adapter{resolve: resolve, run: run, now: now}
}

func (adapter Adapter) Audit(ctx context.Context, root, common string, configuration orchestrationconfig.File, active bool) (domain.SecurityReport, error) {
	physical, err := filepath.EvalSymlinks(root)
	if err != nil || !filepath.IsAbs(physical) || physical != filepath.Clean(root) {
		return domain.SecurityReport{}, errors.New("Cyber repository root is unsafe")
	}
	git, err := adapter.resolve("git")
	if err != nil {
		return domain.SecurityReport{}, errors.New("Git is unavailable")
	}
	head, err := adapter.gitText(ctx, git, physical, []string{"rev-parse", "HEAD"}, 4096)
	if err != nil || len(head) != 40 {
		return domain.SecurityReport{}, errors.New("Cyber cannot establish repository head")
	}
	result, err := adapter.run(ctx, processadapter.Request{
		Executable: git.Path, Arguments: []string{"ls-files", "-z"}, Directory: physical,
		Environment: processadapter.MinimalEnvironment(), MaxOutputBytes: 64 << 20, Timeout: time.Minute,
	})
	if err != nil || result.ExitCode != 0 {
		return domain.SecurityReport{}, errors.New("Cyber cannot enumerate tracked files")
	}
	findings := []domain.SecurityFinding{}
	hasGoAST := false
	for _, relative := range splitNUL(result.Stdout) {
		path, pathErr := safePath(physical, relative)
		if pathErr != nil {
			continue
		}
		info, statErr := os.Stat(path)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > 4<<20 {
			continue
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil || bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
			continue
		}
		fileFindings, usedGoAST := scanFile(relative, data)
		if usedGoAST {
			hasGoAST = true
		}
		findings = append(findings, fileFindings...)
	}
	coverage := []string{"builtin-sast", "secrets", "ci-workflows", "iac-containers", "dependencies"}
	if hasGoAST {
		coverage = append(coverage, "go-ast")
	}
	if gosecFindings, ranGosec := adapter.runGosec(ctx, physical); ranGosec {
		findings = append(findings, gosecFindings...)
		coverage = append(coverage, "gosec")
	}
	mode, isolation := "read-only", "none"
	if active {
		if !configuration.Features.CyberActive {
			return domain.SecurityReport{}, errors.New("active Cyber is default OFF; enable it explicitly in orchestration policy")
		}
		activeFindings, activeErr := adapter.active(ctx, physical, configuration.Cyber)
		if activeErr != nil {
			return domain.SecurityReport{}, activeErr
		}
		findings = append(findings, activeFindings...)
		mode, isolation = "active", "disposable-container"
		coverage = append(coverage, "active-container")
	}
	findings = dedupeFindings(findings)
	sortFindings(findings)
	created := adapter.now().UTC()
	report := domain.SecurityReport{
		Schema: domain.OrchestrationSchema, ID: "cyber-" + head[:12] + "-" + created.Format("20060102T150405Z"),
		RepositoryHead: head, Mode: mode, Isolation: isolation,
		Coverage:     coverage,
		Findings:     findings,
		CreatedAtUTC: created.Format(time.RFC3339), Redacted: false,
	}
	report.Next = "review findings; run l7 cyber remediate --report " + report.ID
	if err := saveReport(common, report); err != nil {
		return domain.SecurityReport{}, err
	}
	return report, nil
}

type regexRule struct {
	pattern     *regexp.Regexp
	id          string
	title       string
	severity    string
	cwe         string
	remediation string
	test        string
}

var (
	secretPatterns = []regexRule{
		{
			pattern:     regexp.MustCompile(`-----BEGIN (?:(?:RSA|EC|DSA|OPENSSH|PGP) )?PRIVATE KEY-----`),
			id:          "secret-private-key",
			title:       "Private key committed to source",
			severity:    "critical",
			cwe:         "CWE-798",
			remediation: "Revoke the credential, remove it from history, and use a secret manager.",
			test:        "secret scanner reports no private key material",
		},
		{
			pattern:     regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`),
			id:          "secret-aws-access-key",
			title:       "AWS access key ID committed to source",
			severity:    "critical",
			cwe:         "CWE-798",
			remediation: "Revoke the IAM key immediately, remove it from history, and migrate to short-lived credentials.",
			test:        "secret scanner reports no AWS access key identifiers",
		},
		{
			pattern:     regexp.MustCompile(`\b(?:ghp_[A-Za-z0-9]{36}|github_pat_[A-Za-z0-9_]{22,82}|gho_[A-Za-z0-9]{36})\b`),
			id:          "secret-github-token",
			title:       "GitHub personal or OAuth token committed to source",
			severity:    "critical",
			cwe:         "CWE-798",
			remediation: "Revoke the GitHub token, purge it from history, and use short-lived OIDC or keychain-backed auth.",
			test:        "secret scanner reports no GitHub tokens",
		},
		{
			pattern:     regexp.MustCompile(`\b(?:sk-ant-[A-Za-z0-9_-]{20,}|sk-proj-[A-Za-z0-9_-]{20,})\b`),
			id:          "secret-ai-provider-key",
			title:       "AI provider API key committed to source",
			severity:    "critical",
			cwe:         "CWE-798",
			remediation: "Revoke the API key, purge it from history, and supply it via environment or OS keychain.",
			test:        "secret scanner reports no provider API keys",
		},
		{
			pattern:     regexp.MustCompile(`\bxox[baprs]-[0-9A-Za-z-]{10,}\b`),
			id:          "secret-slack-token",
			title:       "Slack token committed to source",
			severity:    "critical",
			cwe:         "CWE-798",
			remediation: "Revoke the Slack token, purge it from history, and load credentials from a secret manager.",
			test:        "secret scanner reports no Slack tokens",
		},
	}
	evalPattern                  = regexp.MustCompile(`\beval\s*\(`)
	workflowExprInjectionPattern = regexp.MustCompile(`\$\{\{\s*github\.(?:head_ref|event\.(?:issue\.(?:title|body)|pull_request\.(?:title|body|head\.(?:ref|label))|comment\.body|review\.body|review_comment\.body|discussion\.(?:title|body)|commits\[[^\]]*\]\.message))\s*\}\}`)
	workflowPRTargetHeadPattern  = regexp.MustCompile(`github\.event\.pull_request\.head\.(?:sha|ref)`)
)

func scan(path string, data []byte) []domain.SecurityFinding {
	findings, _ := scanFile(path, data)
	return dedupeFindings(findings)
}

func scanFile(path string, data []byte) ([]domain.SecurityFinding, bool) {
	findings := []domain.SecurityFinding{}
	goASTFindings, usedGoAST := scanGoAST(path, data)
	findings = append(findings, goASTFindings...)

	lines := strings.Split(string(data), "\n")
	ext := strings.ToLower(filepath.Ext(path))
	isJS := ext == ".js" || ext == ".jsx" || ext == ".ts" || ext == ".tsx" || ext == ".mjs" || ext == ".cjs"
	isPy := ext == ".py"
	isWorkflow := isGitHubWorkflowPath(path)

	type rule struct {
		marker      string
		title       string
		severity    string
		cwe         string
		remediation string
		test        string
		scope       string // "", "js", "py", "non-go"
	}
	rules := []rule{
		{"exec.Command(\"sh\", \"-c\"", "Shell command construction", "high", "CWE-78", "Replace shell composition with an exact executable and argv allowlist.", "adversarial metacharacters cannot alter argv", "non-go"},
		{"child_process.exec(", "Shell command execution", "high", "CWE-78", "Use execFile/spawn with fixed argv and validate inputs.", "metacharacter input remains one inert argument", ""},
		{"os.system(", "Shell command execution", "high", "CWE-78", "Use subprocess with shell disabled and fixed argv.", "metacharacter input remains inert", ""},
		{"network_mode: host", "Container host networking enabled", "high", "CWE-668", "Use an isolated internal container network.", "container cannot reach host or Internet", ""},
		{"privileged: true", "Privileged container enabled", "critical", "CWE-250", "Remove privileged mode and drop all capabilities.", "container runs non-root with all capabilities dropped", ""},
		{"InsecureSkipVerify: true", "TLS certificate verification disabled", "high", "CWE-295", "Use system or explicitly pinned trust roots and verify peer identity.", "invalid and attacker-controlled certificates are rejected", "non-go"},
		{"verify=False", "TLS certificate verification disabled", "high", "CWE-295", "Enable certificate and hostname verification.", "invalid and attacker-controlled certificates are rejected", ""},
		{"0.0.0.0/0", "Infrastructure rule exposes all IPv4 addresses", "high", "CWE-284", "Restrict the CIDR to the smallest approved trust boundary.", "policy test rejects public ingress and egress", ""},
		{"\"Action\": \"*\"", "IAM policy grants wildcard actions", "high", "CWE-269", "Replace wildcard actions with the minimum required permissions.", "policy test rejects wildcard privileges", ""},
		{"Access-Control-Allow-Origin", "CORS policy requires trust-boundary review", "medium", "CWE-942", "Use an explicit origin allowlist and credential policy.", "untrusted origins cannot read authenticated responses", ""},
		// JavaScript / TypeScript rules
		{"dangerouslySetInnerHTML", "Unescaped HTML injection sink (dangerouslySetInnerHTML)", "high", "CWE-79", "Sanitize untrusted HTML with a vetted sanitizer or render structured React elements instead.", "XSS payload renders inert text without script execution", "js"},
		{".innerHTML =", "Direct DOM innerHTML assignment", "high", "CWE-79", "Use textContent or sanitized DOM construction instead of innerHTML.", "XSS payload renders inert text without script execution", "js"},
		{".innerHTML=", "Direct DOM innerHTML assignment", "high", "CWE-79", "Use textContent or sanitized DOM construction instead of innerHTML.", "XSS payload renders inert text without script execution", "js"},
		{"document.write(", "Direct document.write DOM injection sink", "high", "CWE-79", "Replace document.write with safe DOM APIs.", "XSS payload cannot inject markup", "js"},
		{"new Function(", "Dynamic code construction via Function constructor", "high", "CWE-95", "Replace dynamic Function construction with static functions or a typed parser.", "untrusted input cannot execute arbitrary JavaScript", "js"},
		{"execSync(", "Shell command execution via execSync", "high", "CWE-78", "Use execFileSync/spawnSync with fixed argv and shell: false.", "metacharacter input remains one inert argument", "js"},
		{"rejectUnauthorized: false", "TLS certificate verification disabled", "high", "CWE-295", "Remove rejectUnauthorized: false and validate peer certificates against trusted CAs.", "invalid and attacker-controlled certificates are rejected", "js"},
		{"NODE_TLS_REJECT_UNAUTHORIZED", "Node TLS verification override detected", "high", "CWE-295", "Do not disable Node TLS certificate verification; configure trusted CA certificates instead.", "TLS verification remains enabled in all environments", "js"},
		// Python rules
		{"pickle.loads(", "Unsafe Python pickle deserialization", "high", "CWE-502", "Replace pickle with a safe serialization format such as JSON with strict schema validation.", "untrusted serialized payload cannot execute arbitrary code", "py"},
		{"pickle.load(", "Unsafe Python pickle deserialization", "high", "CWE-502", "Replace pickle with a safe serialization format such as JSON with strict schema validation.", "untrusted serialized payload cannot execute arbitrary code", "py"},
		{"tempfile.mktemp(", "Insecure temporary file creation (tempfile.mktemp)", "medium", "CWE-377", "Use tempfile.NamedTemporaryFile or tempfile.TemporaryDirectory instead of mktemp.", "temporary files are created atomically with exclusive permissions", "py"},
	}

	for lineNumber, line := range lines {
		// Always scan secrets, even inside comments.
		for _, secret := range secretPatterns {
			if secret.pattern.MatchString(line) {
				findings = append(findings, finding(path, lineNumber+1, secret.title, secret.severity, secret.cwe, secret.id, secret.remediation, secret.test))
			}
		}

		trimmed := strings.TrimSpace(line)
		if trimmed == "" || isCommentLine(trimmed) {
			continue
		}

		for _, current := range rules {
			switch current.scope {
			case "js":
				if !isJS {
					continue
				}
			case "py":
				if !isPy {
					continue
				}
			case "non-go":
				if usedGoAST {
					continue
				}
			}
			if strings.Contains(line, current.marker) {
				findings = append(findings, finding(path, lineNumber+1, current.title, current.severity, current.cwe, current.marker, current.remediation, current.test))
			}
		}

		if (isJS || isPy) && evalPattern.MatchString(line) {
			findings = append(findings, finding(path, lineNumber+1, "Dynamic code evaluation", "high", "CWE-95", "eval(", "Replace dynamic evaluation with a typed parser or explicit dispatch table.", "untrusted input cannot execute code"))
		}
		if isPy {
			if strings.Contains(line, "shell=True") && (strings.Contains(line, "subprocess") || strings.Contains(line, "Popen") || strings.Contains(line, "run(") || strings.Contains(line, "call(") || strings.Contains(line, "check_output(")) {
				findings = append(findings, finding(path, lineNumber+1, "Python subprocess executed with shell=True", "high", "CWE-78", "py:subprocess-shell-true", "Pass an explicit argv list with shell=False.", "metacharacter input remains one inert argument"))
			}
			if strings.Contains(line, "yaml.load(") && !strings.Contains(line, "SafeLoader") && !strings.Contains(line, "CSafeLoader") {
				findings = append(findings, finding(path, lineNumber+1, "Unsafe Python YAML deserialization (yaml.load without SafeLoader)", "high", "CWE-502", "py:yaml-unsafe-load", "Use yaml.safe_load or specify Loader=yaml.SafeLoader.", "untrusted YAML tags cannot instantiate arbitrary Python objects"))
			}
		}
		if !isWorkflow && (strings.HasPrefix(trimmed, "uses:") || strings.Contains(trimmed, " uses: ")) {
			if f, ok := checkActionPin(path, lineNumber+1, trimmed); ok {
				findings = append(findings, f)
			}
		}
	}
	if isWorkflow {
		findings = append(findings, scanGitHubWorkflow(path, lines)...)
	}
	findings = append(findings, dependencyFindings(path, lines)...)
	if strings.EqualFold(filepath.Base(path), "Dockerfile") {
		hasUser, rootUser := false, false
		for _, line := range lines {
			trimmed := strings.TrimSpace(strings.ToLower(line))
			if strings.HasPrefix(trimmed, "user ") {
				hasUser = true
				rootUser = trimmed == "user root" || trimmed == "user 0" || trimmed == "user 0:0"
			}
		}
		if !hasUser || rootUser {
			findings = append(findings, finding(path, 1, "Container image may run as root", "medium", "CWE-250", "docker-user", "Declare a numeric non-root USER in the final stage.", "container process UID is non-zero"))
		}
	}
	return findings, usedGoAST
}

func isCommentLine(trimmed string) bool {
	return strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "/*") || strings.HasPrefix(trimmed, "* ") || trimmed == "*"
}

func isGitHubWorkflowPath(path string) bool {
	slashed := filepath.ToSlash(path)
	lower := strings.ToLower(slashed)
	return strings.HasPrefix(lower, ".github/workflows/") && (strings.HasSuffix(lower, ".yml") || strings.HasSuffix(lower, ".yaml"))
}

func checkActionPin(path string, lineNumber int, trimmed string) (domain.SecurityFinding, bool) {
	index := strings.Index(trimmed, "uses:")
	if index < 0 {
		return domain.SecurityFinding{}, false
	}
	value := strings.TrimSpace(trimmed[index+5:])
	if comment := strings.Index(value, "#"); comment >= 0 {
		value = strings.TrimSpace(value[:comment])
	}
	value = strings.Trim(value, `"'`)
	if !strings.Contains(value, "@") || strings.HasPrefix(value, "./") || strings.HasPrefix(value, "docker://") {
		return domain.SecurityFinding{}, false
	}
	ref := value[strings.LastIndex(value, "@")+1:]
	if len(ref) == 40 && hex(ref) {
		return domain.SecurityFinding{}, false
	}
	return finding(path, lineNumber, "GitHub Action is not pinned to a full commit", "medium", "CWE-829", value, "Pin the action to an audited full commit SHA.", "workflow policy rejects mutable action references"), true
}

func scanGitHubWorkflow(path string, lines []string) []domain.SecurityFinding {
	findings := []domain.SecurityFinding{}
	hasPRTarget := false
	inRunBlock := false
	runIndent := 0
	for index, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if inRunBlock && indent <= runIndent {
			inRunBlock = false
		}
		if strings.HasPrefix(trimmed, "pull_request_target:") || trimmed == "pull_request_target" || strings.Contains(trimmed, "pull_request_target") && strings.HasPrefix(trimmed, "on:") {
			hasPRTarget = true
		}
		if strings.HasPrefix(trimmed, "permissions:") && strings.Contains(strings.ToLower(trimmed), "write-all") {
			findings = append(findings, finding(path, index+1, "GitHub Actions workflow requests write-all permissions", "high", "CWE-269", "gha:permissions-write-all", "Replace write-all with explicit least-privilege permissions per job.", "workflow policy test enforces minimal GITHUB_TOKEN permissions"))
		}
		if strings.HasPrefix(trimmed, "uses:") || strings.Contains(trimmed, " uses: ") {
			if f, ok := checkActionPin(path, index+1, trimmed); ok {
				findings = append(findings, f)
			}
		}
		isRunLine := strings.HasPrefix(trimmed, "run:") || strings.HasPrefix(trimmed, "- run:")
		if isRunLine {
			after := trimmed[strings.Index(trimmed, "run:")+4:]
			if strings.HasPrefix(strings.TrimSpace(after), "|") || strings.HasPrefix(strings.TrimSpace(after), ">") {
				inRunBlock = true
				runIndent = indent
			}
		}
		if (isRunLine || inRunBlock) && workflowExprInjectionPattern.MatchString(line) {
			findings = append(findings, finding(path, index+1, "GitHub Actions script injection via untrusted expression in run step", "high", "CWE-94", "gha:script-injection", "Pass untrusted event fields through an explicit step env: variable and quote \"$VAR\" in shell.", "malicious PR title or branch name cannot execute shell commands"))
		}
		if hasPRTarget && workflowPRTargetHeadPattern.MatchString(line) {
			findings = append(findings, finding(path, index+1, "pull_request_target checks out untrusted PR head ref", "critical", "CWE-829", "gha:pr-target-head-checkout", "Do not check out untrusted pull request head code inside a privileged pull_request_target workflow.", "untrusted fork PR cannot access repository secrets or write tokens"))
		}
	}
	return findings
}

func (adapter Adapter) runGosec(ctx context.Context, physical string) ([]domain.SecurityFinding, bool) {
	if _, err := os.Stat(filepath.Join(physical, "go.mod")); err != nil {
		return nil, false
	}
	gosec, err := adapter.resolve("gosec")
	if err != nil {
		return nil, false
	}
	result, err := adapter.run(ctx, processadapter.Request{
		Executable:     gosec.Path,
		Arguments:      []string{"-fmt", "json", "-quiet", "./..."},
		Directory:      physical,
		Environment:    processadapter.MinimalEnvironment(),
		MaxOutputBytes: 16 << 20,
		Timeout:        3 * time.Minute,
	})
	if err != nil || (result.ExitCode != 0 && result.ExitCode != 1) || len(bytes.TrimSpace(result.Stdout)) == 0 {
		return nil, false
	}
	var payload struct {
		Issues []struct {
			Severity   string `json:"severity"`
			Confidence string `json:"confidence"`
			CWE        struct {
				ID string `json:"id"`
			} `json:"cwe"`
			RuleID  string `json:"rule_id"`
			Details string `json:"details"`
			File    string `json:"file"`
			Line    string `json:"line"`
		} `json:"Issues"`
	}
	if err := json.Unmarshal(result.Stdout, &payload); err != nil {
		return nil, false
	}
	findings := make([]domain.SecurityFinding, 0, len(payload.Issues))
	for _, issue := range payload.Issues {
		rel := issue.File
		if filepath.IsAbs(rel) {
			if computed, relErr := filepath.Rel(physical, rel); relErr == nil && !strings.HasPrefix(computed, "..") {
				rel = computed
			}
		}
		rel = filepath.ToSlash(filepath.Clean(rel))
		line := parseLeadingLine(issue.Line)
		cwe := "CWE-693"
		if id := strings.TrimSpace(issue.CWE.ID); id != "" {
			if strings.HasPrefix(strings.ToUpper(id), "CWE-") {
				cwe = strings.ToUpper(id)
			} else {
				cwe = "CWE-" + id
			}
		}
		sev := normalizeSeverity(issue.Severity)
		title := strings.TrimSpace(issue.Details)
		if issue.RuleID != "" {
			title = "gosec " + issue.RuleID + ": " + title
		}
		f := finding(rel, line, title, sev, cwe, "gosec:"+issue.RuleID, "Remediate the gosec "+issue.RuleID+" issue and add a regression test.", "gosec reports zero "+issue.RuleID+" issues on "+rel)
		if conf := strings.ToLower(strings.TrimSpace(issue.Confidence)); conf != "" {
			f.Confidence = conf
		}
		findings = append(findings, f)
	}
	return findings, true
}

func parseLeadingLine(raw string) int {
	trimmed := strings.TrimSpace(raw)
	if dash := strings.IndexByte(trimmed, '-'); dash > 0 {
		trimmed = trimmed[:dash]
	}
	value, err := strconv.Atoi(trimmed)
	if err != nil || value < 1 {
		return 1
	}
	return value
}

func normalizeSeverity(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "critical":
		return "critical"
	case "high":
		return "high"
	case "medium":
		return "medium"
	default:
		return "low"
	}
}

func dedupeFindings(findings []domain.SecurityFinding) []domain.SecurityFinding {
	rank := map[string]int{"critical": 0, "high": 1, "medium": 2, "low": 3}
	type key struct {
		path string
		line int
		cwe  string
	}
	byKey := make(map[key]int, len(findings))
	out := make([]domain.SecurityFinding, 0, len(findings))
	for _, current := range findings {
		k := key{path: current.Path, line: current.Line, cwe: current.CWE}
		if existingIdx, ok := byKey[k]; ok {
			if rank[current.Severity] < rank[out[existingIdx].Severity] {
				out[existingIdx] = current
			}
			continue
		}
		byKey[k] = len(out)
		out = append(out, current)
	}
	return out
}

func dependencyFindings(path string, lines []string) []domain.SecurityFinding {
	findings := []domain.SecurityFinding{}
	base := strings.ToLower(filepath.Base(path))
	if base == "requirements.txt" {
		for index, line := range lines {
			value := strings.TrimSpace(line)
			if value == "" || strings.HasPrefix(value, "#") || strings.HasPrefix(value, "-") {
				continue
			}
			if !strings.Contains(value, "==") && !strings.Contains(value, " @ ") {
				findings = append(findings, finding(path, index+1, "Python dependency is not exactly pinned", "medium", "CWE-1104", value, "Pin an audited exact version and lock hashes.", "dependency policy rejects floating requirements"))
			}
		}
	}
	if base == "package.json" {
		for index, line := range lines {
			value := strings.ToLower(strings.TrimSpace(line))
			if strings.Contains(value, `: "*"`) || strings.Contains(value, `: "latest"`) || strings.Contains(value, `: "git+`) {
				findings = append(findings, finding(path, index+1, "JavaScript dependency uses a floating source", "medium", "CWE-1104", value, "Use an audited version range with a committed lockfile and integrity data.", "clean install resolves only locked integrity-bound artifacts"))
			}
		}
	}
	return findings
}

func finding(path string, line int, title, severity, cwe, evidence, remediation, test string) domain.SecurityFinding {
	digest := sha256.Sum256([]byte(path + "\x00" + strconv.Itoa(line) + "\x00" + evidence))
	return domain.SecurityFinding{
		ID: fmt.Sprintf("CYBER-%x", digest[:6]), Title: title, Severity: severity, CWE: cwe,
		CVSS:       cvssFor(severity),
		Confidence: "high", Exploitability: "requires confirmation", Path: path, Line: line,
		EvidenceDigest: fmt.Sprintf("sha256:%x", digest), Reproduction: []string{"inspect " + path + ":" + strconv.Itoa(line)},
		Remediation: remediation, VerificationTest: test,
	}
}

func cvssFor(severity string) string {
	switch severity {
	case "critical":
		return "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:C/C:H/I:H/A:H (10.0)"
	case "high":
		return "CVSS:3.1/AV:N/AC:L/PR:L/UI:N/S:U/C:H/I:H/A:H (8.8)"
	case "medium":
		return "CVSS:3.1/AV:L/AC:L/PR:L/UI:R/S:U/C:L/I:L/A:L (5.3)"
	default:
		return "CVSS:3.1/AV:L/AC:H/PR:L/UI:R/S:U/C:L/I:N/A:N (2.5)"
	}
}

func (adapter Adapter) active(ctx context.Context, root string, policy orchestrationconfig.Cyber) ([]domain.SecurityFinding, error) {
	if policy.Runtime != "docker" || policy.ImageDigest == "" || !strings.HasPrefix(policy.ImageDigest, "sha256:") || policy.NetworkPolicy != "internal-only" {
		return nil, errors.New("active Cyber requires a pinned Docker image and internal-only policy")
	}
	docker, err := adapter.resolve("docker")
	if err != nil {
		return nil, errors.New("active Cyber requires Docker or a Docker-compatible OrbStack runtime")
	}
	cosign, err := adapter.resolve("cosign")
	if err != nil {
		return nil, errors.New("active Cyber requires Cosign verification")
	}
	image := policy.Image + "@" + policy.ImageDigest
	verify, err := adapter.run(ctx, processadapter.Request{
		Executable: cosign.Path,
		Arguments:  []string{"verify", "--certificate-identity", policy.SignatureIdentity, "--certificate-oidc-issuer", policy.SignatureIssuer, image},
		Directory:  root, Environment: processadapter.MinimalEnvironment(), MaxOutputBytes: 1 << 20, Timeout: 2 * time.Minute,
	})
	if err != nil || verify.ExitCode != 0 {
		return nil, errors.New("Cyber image signature verification failed")
	}
	lab, err := os.MkdirTemp("", "l7-cyber-lab-")
	if err != nil {
		return nil, errors.New("cannot create Cyber lab")
	}
	defer os.RemoveAll(lab)
	if err := adapter.copyTrackedRepository(ctx, root, lab); err != nil {
		return nil, err
	}
	outputPath := filepath.Join(lab, ".l7-cyber-active.json")
	arguments := []string{
		"run", "--rm", "--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges",
		"--pids-limit=256", "--memory=2g", "--cpus=2", "--user=65532:65532", "--tmpfs=/tmp:rw,noexec,nosuid,size=256m",
		"--mount", "type=bind,src=" + lab + ",dst=/workspace,rw", image,
		"l7-cyber-scan", "--root", "/workspace", "--output", "/workspace/.l7-cyber-active.json",
	}
	runResult, err := adapter.run(ctx, processadapter.Request{
		Executable: docker.Path, Arguments: arguments, Directory: lab, Environment: processadapter.MinimalEnvironment(),
		MaxOutputBytes: 8 << 20, Timeout: 30 * time.Minute,
	})
	if err != nil || runResult.ExitCode != 0 {
		return nil, errors.New("isolated Cyber confirmation failed")
	}
	data, err := localfile.Read(outputPath, maxReportBytes)
	if err != nil {
		return nil, errors.New("isolated Cyber result is unavailable")
	}
	var result struct {
		Schema   int                      `json:"schema"`
		Findings []domain.SecurityFinding `json:"findings"`
	}
	if err := localfile.DecodeJSON(data, &result); err != nil || result.Schema != domain.OrchestrationSchema || len(result.Findings) > 10_000 {
		return nil, errors.New("isolated Cyber result is invalid")
	}
	return result.Findings, nil
}

func RemediationBrief(report domain.SecurityReport) (string, error) {
	if report.Schema != domain.OrchestrationSchema || report.ID == "" || report.RepositoryHead == "" || len(report.Findings) == 0 {
		return "", errors.New("Cyber report has no bounded remediation scope")
	}
	var output strings.Builder
	fmt.Fprintf(&output, "# Cyber Remediation — %s\n\n| Field | Value |\n|---|---|\n| Change ID | `%s-remediation` |\n| Risk tier | `3` |\n| Status | `proposed`; requires fresh owner approval |\n| Source report | `%s` |\n| Candidate head | `%s` |\n\n## Problem\n\nRemediate the independently recorded security findings without changing the source report.\n\n## Scope and acceptance\n\n", report.ID, report.ID, report.ID, report.RepositoryHead)
	for _, finding := range report.Findings {
		fmt.Fprintf(&output, "- `%s` `%s:%d`: %s. Remediation: %s Verification: %s.\n", finding.ID, finding.Path, finding.Line, finding.Title, finding.Remediation, finding.VerificationTest)
	}
	output.WriteString("\n## Rollback\n\nRevert the remediation candidate as one reviewed unit; preserve the source Cyber evidence.\n")
	return output.String(), nil
}

func ExportMarkdown(report domain.SecurityReport) string {
	var output strings.Builder
	fmt.Fprintf(&output, "# L7-Cyber Report %s\n\n- Repository head: `%s`\n- Mode: `%s`\n- Isolation: `%s`\n- Findings: `%d`\n\n", report.ID, report.RepositoryHead, report.Mode, report.Isolation, len(report.Findings))
	for _, finding := range report.Findings {
		fmt.Fprintf(&output, "## %s — %s\n\n- Severity: `%s`\n- Location: `%s:%d`\n- CWE: `%s`\n- CVSS: `%s`\n- Confidence: `%s`\n- Exploitability: `%s`\n- Evidence: `%s`\n- Remediation: %s\n- Verification: %s\n\n", finding.ID, finding.Title, finding.Severity, finding.Path, finding.Line, finding.CWE, finding.CVSS, finding.Confidence, finding.Exploitability, finding.EvidenceDigest, finding.Remediation, finding.VerificationTest)
	}
	return output.String()
}

func ExportJSON(report domain.SecurityReport) ([]byte, error) {
	copy := report
	copy.Redacted = true
	for index := range copy.Findings {
		copy.Findings[index].Reproduction = []string{}
	}
	return json.Marshal(copy)
}

func saveReport(common string, report domain.SecurityReport) error {
	root, err := securityRoot(common)
	if err != nil {
		return err
	}
	if err := localfile.EnsureDirectory(root, 0o700); err != nil {
		return err
	}
	data, err := localfile.EncodeJSON(report)
	if err != nil || len(data) > maxReportBytes {
		return errors.New("Cyber report is invalid or unbounded")
	}
	return localfile.AtomicCreate(filepath.Join(root, report.ID+".json"), data, 0o600)
}

func LoadReport(common, id string) (domain.SecurityReport, error) {
	var report domain.SecurityReport
	if id == "" || strings.ContainsAny(id, "/\\\x00\r\n") {
		return report, errors.New("Cyber report ID is invalid")
	}
	root, err := securityRoot(common)
	if err != nil {
		return report, err
	}
	data, err := localfile.Read(filepath.Join(root, id+".json"), maxReportBytes)
	if err != nil {
		return report, err
	}
	if err := localfile.DecodeJSON(data, &report); err != nil || report.Schema != domain.OrchestrationSchema || report.ID != id {
		return domain.SecurityReport{}, errors.New("Cyber report is invalid")
	}
	return report, nil
}

func securityRoot(common string) (string, error) {
	if !filepath.IsAbs(common) {
		return "", errors.New("Git common directory must be absolute")
	}
	info, err := os.Lstat(filepath.Clean(common))
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", errors.New("Git common directory is unsafe")
	}
	return filepath.Join(filepath.Clean(common), "l7", "security"), nil
}

func (adapter Adapter) gitText(ctx context.Context, executable processadapter.Executable, root string, arguments []string, maximum int) (string, error) {
	result, err := adapter.run(ctx, processadapter.Request{Executable: executable.Path, Arguments: arguments, Directory: root, Environment: processadapter.MinimalEnvironment(), MaxOutputBytes: maximum, Timeout: 30 * time.Second})
	if err != nil || result.ExitCode != 0 {
		return "", errors.New("Git command failed")
	}
	value := strings.TrimSpace(string(result.Stdout))
	if value == "" || strings.ContainsAny(value, "\x00\r\n") {
		return "", errors.New("Git output is invalid")
	}
	return value, nil
}

func splitNUL(data []byte) []string {
	result := []string{}
	for _, value := range bytes.Split(data, []byte{0}) {
		if len(value) > 0 && utf8.Valid(value) {
			result = append(result, filepath.ToSlash(string(value)))
		}
	}
	return result
}

func safePath(root, relative string) (string, error) {
	relative = filepath.ToSlash(filepath.Clean(relative))
	if relative == "." || relative == ".." || filepath.IsAbs(relative) || strings.HasPrefix(relative, "../") || strings.Contains(relative, "\\") {
		return "", errors.New("unsafe Cyber path")
	}
	candidate := filepath.Join(root, filepath.FromSlash(relative))
	physical, err := filepath.EvalSymlinks(candidate)
	if err != nil || (physical != root && !strings.HasPrefix(physical, root+string(filepath.Separator))) {
		return "", errors.New("Cyber path escapes repository")
	}
	return physical, nil
}

func (adapter Adapter) copyTrackedRepository(ctx context.Context, root, destination string) error {
	git, err := adapter.resolve("git")
	if err != nil {
		return errors.New("Git is unavailable for isolated Cyber copy")
	}
	result, err := adapter.run(ctx, processadapter.Request{Executable: git.Path, Arguments: []string{"ls-files", "-z"}, Directory: root, Environment: processadapter.MinimalEnvironment(), MaxOutputBytes: 64 << 20, Timeout: time.Minute})
	if err != nil || result.ExitCode != 0 {
		return errors.New("cannot enumerate tracked Cyber copy")
	}
	for _, relative := range splitNUL(result.Stdout) {
		source, err := safePath(root, relative)
		if err != nil || secretPath(relative) {
			continue
		}
		info, err := os.Stat(source)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 32<<20 {
			continue
		}
		data, err := os.ReadFile(source)
		if err != nil {
			return err
		}
		if likelySecret(data) {
			continue
		}
		target := filepath.Join(destination, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(target, data, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func secretPath(relative string) bool {
	base := strings.ToLower(filepath.Base(relative))
	return base == ".env" || strings.HasPrefix(base, ".env.") || strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") || strings.HasSuffix(base, ".p12") || strings.Contains(base, "credential")
}

func likelySecret(data []byte) bool {
	upper := strings.ToUpper(string(data))
	for _, marker := range []string{"-----BEGIN PRIVATE KEY-----", "AWS_SECRET_ACCESS_KEY=", "OPENAI_API_KEY=", "ANTHROPIC_API_KEY=", "API_KEY=", "PASSWORD=", "SECRET=", "TOKEN="} {
		if strings.Contains(upper, marker) {
			return true
		}
	}
	return false
}

func hex(value string) bool {
	for _, character := range value {
		if (character < '0' || character > '9') && (character < 'a' || character > 'f') && (character < 'A' || character > 'F') {
			return false
		}
	}
	return value != ""
}

func sortFindings(findings []domain.SecurityFinding) {
	rank := map[string]int{"critical": 0, "high": 1, "medium": 2, "low": 3}
	sort.Slice(findings, func(i, j int) bool {
		if rank[findings[i].Severity] != rank[findings[j].Severity] {
			return rank[findings[i].Severity] < rank[findings[j].Severity]
		}
		if findings[i].Path != findings[j].Path {
			return findings[i].Path < findings[j].Path
		}
		if findings[i].Line != findings[j].Line {
			return findings[i].Line < findings[j].Line
		}
		return findings[i].ID < findings[j].ID
	})
}
