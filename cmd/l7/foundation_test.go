package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAssessFoundationVerifiesCurrentRepository(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	repoRoot := filepath.Clean(filepath.Join(cwd, "..", ".."))
	report := assessFoundation(repoRoot)
	if !report.Present || !report.Complete || report.Gate != "open" || report.FirstIncomplete != "" {
		t.Fatalf("expected live repository foundation to verify complete: %+v", report)
	}
	if len(report.Steps) != 6 {
		t.Fatalf("expected 6 foundation steps, got %d", len(report.Steps))
	}
	for _, step := range report.Steps {
		if !step.Verified || len(step.EvidenceFiles) == 0 || len(step.MissingFiles) != 0 {
			t.Fatalf("step %d (%s) failed verification: %+v", step.Number, step.ID, step)
		}
	}
}

func TestAssessFoundationHoldsWhenDocumentMissing(t *testing.T) {
	root := t.TempDir()
	report := assessFoundation(root)
	if report.Present || report.Complete || report.Gate != "hold" || report.FirstIncomplete != "requirements" {
		t.Fatalf("expected hold at requirements when doc is missing: %+v", report)
	}
}

func TestAssessFoundationRejectsCompleteLabelWhenEvidenceFileMissing(t *testing.T) {
	root := t.TempDir()
	writeFoundationFixtureFile(t, root, "docs/artifacts/requirements.md", "# Requirements\n")
	writeFoundationFixtureFile(t, root, "docs/artifacts/feature-backlog.md", "# Backlog\n")
	// Intentionally omit docs/artifacts/architecture.md even though the table claims "complete".
	writeFoundationFixtureFile(t, root, "docs/artifacts/technology-selection.md", "# Tech\n")
	writeFoundationFixtureFile(t, root, "Makefile", "all:\n")
	writeFoundationFixtureFile(t, root, "docs/artifacts/orchestration-plan.md", "# Plan\n")
	doc := `# Product foundation status

| Step | Status | Assessed complete at |
|---|---|---|
| 1. Requirements | ` + "`complete`" + ` | ` + "`abc`" + ` |
| 2. Feature backlog | ` + "`complete`" + ` | ` + "`abc`" + ` |
| 3. Architecture | ` + "`complete`" + ` | ` + "`abc`" + ` |
| 4. Technology selection | ` + "`complete`" + ` | ` + "`abc`" + ` |
| 5. Harness | ` + "`complete`" + ` | ` + "`abc`" + ` |
| 6. Orchestration plan | ` + "`complete`" + ` | ` + "`abc`" + ` |

## 1. Requirements
| Criterion | Evidence |
|---|---|
| Problem | ` + "`docs/artifacts/requirements.md`" + ` |

## 2. Feature backlog
| Criterion | Evidence |
|---|---|
| Backlog | ` + "`docs/artifacts/feature-backlog.md`" + ` |

## 3. Architecture
| Criterion | Evidence |
|---|---|
| Options | ` + "`docs/artifacts/architecture.md`" + ` |

## 4. Technology selection
| Criterion | Evidence |
|---|---|
| Stack | ` + "`docs/artifacts/technology-selection.md`" + ` |

## 5. Harness
| Criterion | Evidence |
|---|---|
| Lint | ` + "`Makefile`" + ` |

## 6. Orchestration plan
| Criterion | Evidence |
|---|---|
| Waves | ` + "`docs/artifacts/orchestration-plan.md`" + ` |
`
	writeFoundationFixtureFile(t, root, "docs/foundation/README.md", doc)
	report := assessFoundation(root)
	if !report.Present || report.Complete || report.Gate != "hold" {
		t.Fatalf("expected foundation gate to hold when cited evidence is missing: %+v", report)
	}
	if report.FirstIncomplete != "architecture" {
		t.Fatalf("expected first_incomplete=architecture, got %q (%+v)", report.FirstIncomplete, report)
	}
	if len(report.Steps[2].MissingFiles) != 1 || report.Steps[2].MissingFiles[0] != "docs/artifacts/architecture.md" {
		t.Fatalf("expected missing docs/artifacts/architecture.md, got %+v", report.Steps[2])
	}
}

func writeFoundationFixtureFile(t *testing.T, root, relative, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
