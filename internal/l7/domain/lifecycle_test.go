package domain

import "testing"

func TestRiskTierAndScopeContains(t *testing.T) {
	if TierRoutine.Valid() != true || TierProduct.Valid() != true || TierHighRisk.Valid() != true || RiskTier(0).Valid() || RiskTier(4).Valid() {
		t.Fatal("unexpected RiskTier.Valid() results")
	}
	scope := []string{"README.md", "internal/api/**"}
	if !ScopeContains(scope, "README.md") || !ScopeContains(scope, "internal/api/handler.go") || ScopeContains(scope, "internal/other/file.go") || ScopeContains(scope, "internal/api/") {
		t.Fatal("unexpected ScopeContains behavior")
	}
}
