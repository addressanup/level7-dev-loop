package domain

type RiskTier uint8

const (
	TierRoutine  RiskTier = 1
	TierProduct  RiskTier = 2
	TierHighRisk RiskTier = 3
)

func (tier RiskTier) Valid() bool {
	return tier >= TierRoutine && tier <= TierHighRisk
}

type RepositoryLocation struct {
	Root      string
	CommonDir string
	Head      string
	Tree      string
}

type RepositorySnapshot struct {
	RepositoryLocation
	Base         string
	ChangedPaths []string
}

func ScopeContains(scope []string, relative string) bool {
	for _, declared := range scope {
		if declared == relative {
			return true
		}
		if hasSuffix(declared, "/**") {
			prefix := declared[:len(declared)-2]
			if hasPrefix(relative, prefix) && len(relative) > len(prefix) {
				return true
			}
		}
	}
	return false
}

func hasPrefix(value, prefix string) bool {
	return len(value) >= len(prefix) && value[:len(prefix)] == prefix
}

func hasSuffix(value, suffix string) bool {
	return len(value) >= len(suffix) && value[len(value)-len(suffix):] == suffix
}
