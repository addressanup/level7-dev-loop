package main

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/localfile"
)

const (
	foundationDocRelative = "docs/foundation/README.md"
	maxFoundationDocBytes = 1 << 20
)

type foundationStepSpec struct {
	Number int
	ID     string
	Title  string
}

var foundationStepSpecs = []foundationStepSpec{
	{Number: 1, ID: "requirements", Title: "Requirements"},
	{Number: 2, ID: "feature-backlog", Title: "Feature backlog"},
	{Number: 3, ID: "architecture", Title: "Architecture"},
	{Number: 4, ID: "technology-selection", Title: "Technology selection"},
	{Number: 5, ID: "harness", Title: "Harness"},
	{Number: 6, ID: "orchestration-plan", Title: "Orchestration plan"},
}

type foundationStep struct {
	Number         int      `json:"number"`
	ID             string   `json:"id"`
	Title          string   `json:"title"`
	RecordedStatus string   `json:"recorded_status"`
	Verified       bool     `json:"verified"`
	EvidenceFiles  []string `json:"evidence_files"`
	MissingFiles   []string `json:"missing_files,omitempty"`
	Reason         string   `json:"reason,omitempty"`
}

type foundationReport struct {
	Document        string           `json:"document"`
	Present         bool             `json:"present"`
	Complete        bool             `json:"complete"`
	Gate            string           `json:"gate"`
	FirstIncomplete string           `json:"first_incomplete,omitempty"`
	Steps           []foundationStep `json:"steps"`
}

func assessFoundation(repoRoot string) foundationReport {
	report := foundationReport{
		Document: foundationDocRelative,
		Gate:     "hold",
		Steps:    make([]foundationStep, 0, len(foundationStepSpecs)),
	}
	physicalRoot, rootErr := filepath.EvalSymlinks(repoRoot)
	if rootErr != nil || !filepath.IsAbs(physicalRoot) {
		for _, spec := range foundationStepSpecs {
			report.Steps = append(report.Steps, foundationStep{
				Number: spec.Number, ID: spec.ID, Title: spec.Title,
				RecordedStatus: "missing", Verified: false,
				EvidenceFiles: []string{}, Reason: "repository root is unavailable",
			})
		}
		report.FirstIncomplete = foundationStepSpecs[0].ID
		return report
	}
	docPath := filepath.Join(physicalRoot, filepath.FromSlash(foundationDocRelative))
	data, err := localfile.Read(docPath, maxFoundationDocBytes)
	if err != nil {
		for _, spec := range foundationStepSpecs {
			report.Steps = append(report.Steps, foundationStep{
				Number: spec.Number, ID: spec.ID, Title: spec.Title,
				RecordedStatus: "missing", Verified: false,
				EvidenceFiles: []string{}, Reason: "docs/foundation/README.md is absent",
			})
		}
		report.FirstIncomplete = foundationStepSpecs[0].ID
		return report
	}
	report.Present = true
	lines := strings.Split(string(data), "\n")
	recorded := parseFoundationSummaryTable(lines)
	sectionFiles := parseFoundationEvidenceFiles(lines)

	allVerified := true
	for _, spec := range foundationStepSpecs {
		status := recorded[spec.Number]
		if status == "" {
			status = "missing"
		}
		cited := sectionFiles[spec.Number]
		if cited == nil {
			cited = []string{}
		}
		missing := []string{}
		for _, rel := range cited {
			if !foundationFileExists(physicalRoot, rel) {
				missing = append(missing, rel)
			}
		}
		step := foundationStep{
			Number:         spec.Number,
			ID:             spec.ID,
			Title:          spec.Title,
			RecordedStatus: status,
			EvidenceFiles:  cited,
			MissingFiles:   missing,
		}
		switch {
		case status != "complete":
			step.Verified = false
			step.Reason = "recorded status is " + status + ", not complete"
		case len(cited) == 0:
			step.Verified = false
			step.Reason = "no repository evidence files cited in step table"
		case len(missing) > 0:
			step.Verified = false
			step.Reason = "cited evidence files are missing on disk"
		default:
			step.Verified = true
		}
		if !step.Verified {
			allVerified = false
			if report.FirstIncomplete == "" {
				report.FirstIncomplete = step.ID
			}
		}
		report.Steps = append(report.Steps, step)
	}
	report.Complete = allVerified
	if allVerified {
		report.Gate = "open"
	}
	return report
}

func parseFoundationSummaryTable(lines []string) map[int]string {
	statuses := map[int]string{}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			break
		}
		if !strings.HasPrefix(trimmed, "|") {
			continue
		}
		cells := splitMarkdownRow(trimmed)
		if len(cells) < 2 {
			continue
		}
		stepNum, ok := parseStepPrefix(cells[0])
		if !ok {
			continue
		}
		status := strings.ToLower(strings.TrimSpace(strings.Trim(cells[1], "`")))
		if status != "" {
			statuses[stepNum] = status
		}
	}
	return statuses
}

func parseFoundationEvidenceFiles(lines []string) map[int][]string {
	byStep := map[int]map[string]struct{}{}
	currentStep := 0
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			heading := strings.TrimSpace(strings.TrimPrefix(trimmed, "## "))
			if stepNum, ok := parseStepPrefix(heading); ok {
				currentStep = stepNum
			} else {
				currentStep = 0
			}
			continue
		}
		if currentStep == 0 || !strings.HasPrefix(trimmed, "|") {
			continue
		}
		cells := splitMarkdownRow(trimmed)
		if len(cells) < 2 {
			continue
		}
		if strings.EqualFold(cells[0], "Criterion") || strings.HasPrefix(cells[0], "---") {
			continue
		}
		for _, token := range extractBackticks(cells[1]) {
			if looksLikeRepoPath(token) {
				if byStep[currentStep] == nil {
					byStep[currentStep] = map[string]struct{}{}
				}
				byStep[currentStep][filepath.ToSlash(filepath.Clean(token))] = struct{}{}
			}
		}
	}
	out := make(map[int][]string, len(byStep))
	for step, set := range byStep {
		files := make([]string, 0, len(set))
		for file := range set {
			files = append(files, file)
		}
		sort.Strings(files)
		out[step] = files
	}
	return out
}

func splitMarkdownRow(trimmed string) []string {
	inner := strings.TrimPrefix(trimmed, "|")
	inner = strings.TrimSuffix(inner, "|")
	parts := strings.Split(inner, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func parseStepPrefix(text string) (int, bool) {
	dot := strings.IndexByte(text, '.')
	if dot <= 0 {
		return 0, false
	}
	num, err := strconv.Atoi(strings.TrimSpace(text[:dot]))
	if err != nil || num < 1 || num > len(foundationStepSpecs) {
		return 0, false
	}
	return num, true
}

func extractBackticks(text string) []string {
	tokens := []string{}
	for {
		start := strings.IndexByte(text, '`')
		if start < 0 {
			break
		}
		rest := text[start+1:]
		end := strings.IndexByte(rest, '`')
		if end < 0 {
			break
		}
		tokens = append(tokens, rest[:end])
		text = rest[end+1:]
	}
	return tokens
}

func looksLikeRepoPath(token string) bool {
	if token == "" || strings.ContainsAny(token, " \t\r\n*?<>|\"'") || strings.HasPrefix(token, "-") || strings.HasPrefix(token, "/") || strings.Contains(token, "://") {
		return false
	}
	switch token {
	case "Makefile", "README.md", "go.mod", "go.sum", ".go-version", ".env.example", "AGENTS.md", "CLAUDE.md", "package.json", "Cargo.toml", "pyproject.toml", "Dockerfile":
		return true
	}
	if !strings.Contains(token, "/") {
		return false
	}
	cleaned := filepath.ToSlash(filepath.Clean(token))
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return false
	}
	first := cleaned[:strings.IndexByte(cleaned, '/')]
	// Exclude domain-qualified module paths such as github.com/org/repo while allowing hidden dirs like .github or .l7.
	if !strings.HasPrefix(first, ".") && strings.Contains(first, ".") {
		return false
	}
	base := filepath.Base(cleaned)
	return strings.Contains(base, ".") || base == "Makefile" || base == "Dockerfile"
}

func foundationFileExists(physicalRoot, relative string) bool {
	cleaned := filepath.ToSlash(filepath.Clean(relative))
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || filepath.IsAbs(cleaned) {
		return false
	}
	candidate := filepath.Join(physicalRoot, filepath.FromSlash(cleaned))
	physical, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return false
	}
	if physical != physicalRoot && !strings.HasPrefix(physical, physicalRoot+string(filepath.Separator)) {
		return false
	}
	info, err := os.Stat(physical)
	return err == nil && info.Mode().IsRegular()
}
