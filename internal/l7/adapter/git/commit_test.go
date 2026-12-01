package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/addressanup/level7-dev-loop/internal/l7/domain"
)

func TestControlledCommitAdvancesExpectedHeadWithExactPaths(t *testing.T) {
	repository, base := initializedRepository(t)
	configureIdentity(t, repository)
	writeFile(t, filepath.Join(repository, "change.txt"), "candidate")
	adapter := testAdapter(t, DefaultMaxOutput, DefaultMaxPaths)
	pending, err := adapter.Pending(context.Background(), repository)
	if err != nil || strings.Join(pending.Paths, "|") != "change.txt" || pending.IndexDirty {
		t.Fatalf("Pending()=%+v error=%v", pending, err)
	}
	location, err := adapter.Commit(context.Background(), commitRequest(pending, []string{"change.txt"}))
	if err != nil || location.Head == base || location.Tree == pending.Tree {
		t.Fatalf("Commit()=%+v error=%v", location, err)
	}
	changed := strings.TrimSpace(runGit(t, repository, "diff", "--name-only", base, location.Head))
	if changed != "change.txt" {
		t.Fatalf("committed paths=%q", changed)
	}
	addition, err := adapter.PathCommit(context.Background(), repository, "change.txt")
	if err != nil || addition != location.Head {
		t.Fatalf("PathCommit()=%q error=%v", addition, err)
	}
	matches, err := adapter.CommitMatches(context.Background(), repository, location.Head, base, "feat(test): commit bounded change")
	if err != nil || !matches {
		t.Fatalf("CommitMatches()=%v error=%v", matches, err)
	}
	matches, err = adapter.CommitMatches(context.Background(), repository, location.Head, base, "fix(test): wrong subject")
	if err != nil || matches {
		t.Fatalf("wrong-subject CommitMatches()=%v error=%v", matches, err)
	}
	paths, err := adapter.CommitPaths(context.Background(), repository, base, location.Head)
	if err != nil || strings.Join(paths, "|") != "change.txt" {
		t.Fatalf("CommitPaths()=%v error=%v", paths, err)
	}
	tree, err := adapter.CommitTree(context.Background(), repository, location.Head)
	if err != nil || tree != location.Tree {
		t.Fatalf("CommitTree()=%q error=%v", tree, err)
	}
}

func TestControlledCommitRejectsUnexpectedPathsAndStaleHead(t *testing.T) {
	repository, _ := initializedRepository(t)
	configureIdentity(t, repository)
	writeFile(t, filepath.Join(repository, "allowed.txt"), "allowed")
	writeFile(t, filepath.Join(repository, "outside.txt"), "outside")
	adapter := testAdapter(t, DefaultMaxOutput, DefaultMaxPaths)
	pending, err := adapter.Pending(context.Background(), repository)
	if err != nil {
		t.Fatal(err)
	}
	request := commitRequest(pending, []string{"allowed.txt"})
	if _, err := adapter.Commit(context.Background(), request); err == nil || !strings.Contains(err.Error(), "exact commit path set") {
		t.Fatalf("scope-expanded Commit() error=%v", err)
	}
	request.Paths = append([]string{}, pending.Paths...)
	request.ExpectedCommit = strings.Repeat("f", 40)
	if _, err := adapter.Commit(context.Background(), request); err == nil || !strings.Contains(err.Error(), "changed before commit") {
		t.Fatalf("stale Commit() error=%v", err)
	}
}

func TestControlledCommitRejectsPreexistingIndexState(t *testing.T) {
	repository, _ := initializedRepository(t)
	configureIdentity(t, repository)
	writeFile(t, filepath.Join(repository, "change.txt"), "candidate")
	runGit(t, repository, "add", "--", "change.txt")
	adapter := testAdapter(t, DefaultMaxOutput, DefaultMaxPaths)
	pending, err := adapter.Pending(context.Background(), repository)
	if err != nil || !pending.IndexDirty {
		t.Fatalf("Pending()=%+v error=%v", pending, err)
	}
	if _, err := adapter.Commit(context.Background(), commitRequest(pending, pending.Paths)); err == nil || !strings.Contains(err.Error(), "index changed") {
		t.Fatalf("index-dirty Commit() error=%v", err)
	}
}

func TestControlledCommitRetainsHookFailureAndUserWork(t *testing.T) {
	repository, _ := initializedRepository(t)
	configureIdentity(t, repository)
	writeFile(t, filepath.Join(repository, "change.txt"), "candidate")
	hook := filepath.Join(repository, ".git", "hooks", "pre-commit")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 9\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	adapter := testAdapter(t, DefaultMaxOutput, DefaultMaxPaths)
	pending, err := adapter.Pending(context.Background(), repository)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Commit(context.Background(), commitRequest(pending, pending.Paths)); err == nil || !strings.Contains(err.Error(), "failed with exit") {
		t.Fatalf("hook-failed Commit() error=%v", err)
	}
	after, err := adapter.Pending(context.Background(), repository)
	if err != nil || strings.Join(after.Paths, "|") != "change.txt" || after.IndexDirty {
		t.Fatalf("user work after hook failure=%+v error=%v (index should be unstaged cleanly)", after, err)
	}
	if err := os.Remove(hook); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Commit(context.Background(), commitRequest(after, after.Paths)); err != nil {
		t.Fatalf("retry Commit() after clearing hook failed: %v", err)
	}
}

func TestControlledCommitUsesGlobalGitConfigIdentity(t *testing.T) {
	repository, base := initializedRepository(t)
	home := t.TempDir()
	globalConfig := filepath.Join(home, ".gitconfig")
	if err := os.WriteFile(globalConfig, []byte("[user]\n\tname = Global Author\n\temail = global@example.invalid\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", globalConfig)
	writeFile(t, filepath.Join(repository, "global.txt"), "from global identity")
	adapter := testAdapter(t, DefaultMaxOutput, DefaultMaxPaths)
	pending, err := adapter.Pending(context.Background(), repository)
	if err != nil {
		t.Fatal(err)
	}
	location, err := adapter.Commit(context.Background(), commitRequest(pending, []string{"global.txt"}))
	if err != nil || location.Head == base {
		t.Fatalf("Commit() with global identity=%+v error=%v", location, err)
	}
	author := strings.TrimSpace(runGit(t, repository, "show", "--no-patch", "--format=%an <%ae>", location.Head))
	if author != "Global Author <global@example.invalid>" {
		t.Fatalf("author = %q, want Global Author <global@example.invalid>", author)
	}
}

func TestPathSetDigestIsOrderIndependentAndFramed(t *testing.T) {
	left := PathSetDigest([]string{"ab", "c"})
	if left != PathSetDigest([]string{"c", "ab"}) || left == PathSetDigest([]string{"a", "bc"}) || len(left) != 64 || left == strings.Repeat("0", 64) {
		t.Fatalf("unexpected path-set digest %q", left)
	}
}

func commitRequest(pending domain.PendingChanges, paths []string) domain.CommitRequest {
	return domain.CommitRequest{
		Root: pending.Root, ExpectedCommit: pending.Head, ExpectedTree: pending.Tree,
		Paths: append([]string{}, paths...), Message: "feat(test): commit bounded change",
		MaxOutputBytes: DefaultMaxOutput, MaxPaths: DefaultMaxPaths, MaxCommandSeconds: 30,
	}
}

func configureIdentity(t *testing.T, repository string) {
	t.Helper()
	runGit(t, repository, "config", "user.name", "Level Seven")
	runGit(t, repository, "config", "user.email", "l7@example.invalid")
}
