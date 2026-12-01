package domain

type CandidateIdentity struct {
	Commit string
	Tree   string
}

type PendingChanges struct {
	RepositoryLocation
	Paths      []string
	IndexDirty bool
}

type CommitRequest struct {
	Root              string
	ExpectedCommit    string
	ExpectedTree      string
	Paths             []string
	Message           string
	MaxOutputBytes    int
	MaxPaths          int
	MaxCommandSeconds int
}

type ReviewDecision string

const (
	DecisionGO   ReviewDecision = "GO"
	DecisionNoGO ReviewDecision = "NO_GO"
)

func (decision ReviewDecision) Valid() bool {
	return decision == DecisionGO || decision == DecisionNoGO
}

type VerificationCommand struct {
	Name      string
	Argv      []string
	Benchmark bool
}

type CheckResult struct {
	Name      string
	Benchmark bool
	Passed    bool
	ExitCode  int
	Code      string
	Message   string
}

func ConventionalSubject(value string) bool {
	if len(value) < 8 || len(value) > 160 || value[0] < 'a' || value[0] > 'z' {
		return false
	}
	colon := -1
	for index, character := range []byte(value) {
		if character == '\n' || character == '\r' || character == 0 || character == 0x7f || character < 0x20 {
			return false
		}
		if character == ':' && colon == -1 {
			colon = index
		}
	}
	if colon < 3 || colon+2 >= len(value) || value[colon+1] != ' ' {
		return false
	}
	for _, character := range []byte(value[:colon]) {
		if (character < 'a' || character > 'z') && (character < '0' || character > '9') && character != '(' && character != ')' && character != '-' && character != '_' && character != '!' {
			return false
		}
	}
	return value[colon+2] != ' '
}
