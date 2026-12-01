package domain

import (
	"strings"
	"testing"
)

func TestMergeReceiptValidChecksExactLocalBranchAndBindings(t *testing.T) {
	valid := MergeReceipt{
		ChangeID: "change-1", TargetRef: "refs/heads/main",
		PreviousCommit:      strings.Repeat("a", 40),
		Candidate:           CandidateIdentity{Commit: strings.Repeat("b", 40), Tree: strings.Repeat("c", 40)},
		ConfigurationDigest: strings.Repeat("d", 64),
		VerificationCommit:  strings.Repeat("e", 40),
		ReviewCommit:        strings.Repeat("f", 40),
	}
	if !MergeReceiptValid(valid) {
		t.Fatal("valid merge receipt rejected")
	}
	badRef := valid
	badRef.TargetRef = "refs/remotes/origin/main"
	if MergeReceiptValid(badRef) {
		t.Fatal("non-local branch ref accepted")
	}
	sameCommit := valid
	sameCommit.Candidate.Commit = valid.PreviousCommit
	if MergeReceiptValid(sameCommit) {
		t.Fatal("no-op merge receipt accepted")
	}
}
