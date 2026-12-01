package domain

import "testing"

func TestConventionalSubjectValidation(t *testing.T) {
	for _, valid := range []string{"feat(crew): add handler", "fix: guard edge case", "chore!: drop legacy"} {
		if !ConventionalSubject(valid) {
			t.Fatalf("ConventionalSubject(%q) = false, want true", valid)
		}
	}
	for _, invalid := range []string{"", "short", "Feat: caps", "feat:no-space", "feat:  double", "feat: line\nbreak"} {
		if ConventionalSubject(invalid) {
			t.Fatalf("ConventionalSubject(%q) = true, want false", invalid)
		}
	}
}
