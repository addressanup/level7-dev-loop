package memory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/addressanup/level7-dev-loop/internal/l7/adapter/orchestrationconfig"
	processadapter "github.com/addressanup/level7-dev-loop/internal/l7/adapter/process"
)

type fakeEmbedder struct{}

func (fakeEmbedder) Embed(_ context.Context, texts []string) (int, int, [][]float32, error) {
	vectors := make([][]float32, len(texts))
	for index := range vectors {
		vectors[index] = []float32{float32(index + 1), 1}
	}
	return 7, 2, vectors, nil
}

func TestIncrementalSyncReusesContentAddressedSegmentsAndRebuildsIndexes(t *testing.T) {
	root := gitRepository(t)
	write(t, root, "app.ts", "export function first() { return 1 }\n")
	git(t, root, "add", "app.ts")
	git(t, root, "-c", "user.name=L7", "-c", "user.email=l7@example.invalid", "commit", "-q", "-m", "app")
	common := strings.TrimSpace(git(t, root, "rev-parse", "--git-common-dir"))
	if !filepath.IsAbs(common) {
		common = filepath.Join(root, common)
	}
	adapter := New(nil)
	if _, err := adapter.Sync(context.Background(), root, common, orchestrationconfig.Default().Memory); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(common, "l7", "memory", "manifest.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest memoryManifest
	if json.Unmarshal(data, &manifest) != nil || len(manifest.Files) < 2 {
		t.Fatalf("invalid manifest: %s", data)
	}
	segmentPath := filepath.Join(common, "l7", "memory", "segments", strings.TrimPrefix(manifest.Files[0].Segment, "sha256:")+".json")
	before, err := os.Stat(segmentPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(common, "l7", "memory", "lexical.json"), []byte(`{"schema":1,"terms":{"broken":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Sync(context.Background(), root, common, orchestrationconfig.Default().Memory); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(segmentPath)
	if err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("unchanged segment was rewritten: before=%v after=%v err=%v", before.ModTime(), after.ModTime(), err)
	}
	if matches, err := adapter.Query(context.Background(), common, "first", 5); err != nil || len(matches) == 0 {
		t.Fatalf("rebuilt lexical index is unusable: matches=%#v err=%v", matches, err)
	}
}

func TestConcurrentSyncLockFailsClosedWithoutCorruptingState(t *testing.T) {
	root := gitRepository(t)
	common := strings.TrimSpace(git(t, root, "rev-parse", "--git-common-dir"))
	if !filepath.IsAbs(common) {
		common = filepath.Join(root, common)
	}
	release, err := syncLock(common)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := New(nil).Sync(context.Background(), root, common, orchestrationconfig.Default().Memory); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("concurrent sync did not fail closed: %v", err)
	}
}

func TestSyncBuildsLanguageGraphExcludesSecretsAndQueries(t *testing.T) {
	root := gitRepository(t)
	write(t, root, "main.go", "package sample\nimport \"fmt\"\nfunc Run() { fmt.Println(\"ok\") }\n")
	write(t, root, "web.ts", "import { x } from 'pkg'\nexport function render() { return x }\n")
	write(t, root, "worker.py", "from pkg import item\ndef execute():\n    return item\n")
	write(t, root, ".env", "OPENAI_API_KEY=secret\n")
	write(t, root, "session.transcript", "user and agent transcript\n")
	git(t, root, "add", "main.go", "web.ts", "worker.py", "session.transcript")
	git(t, root, "-c", "user.name=L7", "-c", "user.email=l7@example.invalid", "commit", "-q", "-m", "sources")
	common := strings.TrimSpace(git(t, root, "rev-parse", "--git-common-dir"))
	if !filepath.IsAbs(common) {
		common = filepath.Join(root, common)
	}
	adapter := NewWith(nil, nil, fakeEmbedder{}, func() time.Time { return time.Date(2026, 8, 31, 0, 0, 0, 0, time.UTC) })
	graph, err := adapter.Sync(context.Background(), root, common, orchestrationconfig.Default().Memory)
	if err != nil || graph.EmbeddingRevision != 7 || graph.EmbeddingDimension != 2 {
		t.Fatalf("graph=%#v err=%v", graph, err)
	}
	for _, node := range graph.Nodes {
		if node.Path == ".env" || node.Path == "session.transcript" || strings.Contains(node.Summary, "secret") {
			t.Fatalf("secret indexed: %#v", node)
		}
	}
	matches, err := adapter.Query(context.Background(), common, "render web", 10)
	if err != nil || len(matches) == 0 || matches[0].Node.Path != "web.ts" {
		t.Fatalf("matches=%#v err=%v", matches, err)
	}
}

func TestCorruptGraphFailsClosedAndResyncRecovers(t *testing.T) {
	root := gitRepository(t)
	common := strings.TrimSpace(git(t, root, "rev-parse", "--git-common-dir"))
	if !filepath.IsAbs(common) {
		common = filepath.Join(root, common)
	}
	adapter := New(nil)
	if _, err := adapter.Sync(context.Background(), root, common, orchestrationconfig.Default().Memory); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(common, "l7", "memory", "graph.json")
	if err := os.WriteFile(path, []byte(`{"schema":1,"unknown":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Query(context.Background(), common, "readme", 10); err == nil {
		t.Fatal("corrupt graph was accepted")
	}
	if _, err := adapter.Sync(context.Background(), root, common, orchestrationconfig.Default().Memory); err != nil {
		t.Fatal(err)
	}
}

type countingEmbedder struct {
	calls int
	texts int
}

func (c *countingEmbedder) ProviderName() string { return "counting_test_embedder" }

func (c *countingEmbedder) Embed(ctx context.Context, texts []string) (int, int, [][]float32, error) {
	c.calls++
	c.texts += len(texts)
	return (LocalHashEmbedder{}).Embed(ctx, texts)
}

type failingEmbedder struct{}

func (failingEmbedder) ProviderName() string { return "apple_natural_language" }

func (failingEmbedder) Embed(context.Context, []string) (int, int, [][]float32, error) {
	return 0, 0, nil, errors.New("helper unavailable")
}

func TestCodeAwareTokensAndBM25Ranking(t *testing.T) {
	root := gitRepository(t)
	write(t, root, "git_identity.go", "package repo\nfunc ResolveCommitIdentity() string { return \"ok\" }\n")
	write(t, root, "common_a.go", "package repo\nfunc helperA() string { return \"config config config\" }\n")
	write(t, root, "common_b.go", "package repo\nfunc helperB() string { return \"config config config\" }\n")
	write(t, root, "internal/quota/rate_limit_budget.go", "package quota\nfunc enforce_rate_limit_budget() bool { return true }\n")
	git(t, root, "add", "git_identity.go", "common_a.go", "common_b.go", "internal/quota/rate_limit_budget.go")
	git(t, root, "-c", "user.name=L7", "-c", "user.email=l7@example.invalid", "commit", "-q", "-m", "bm25 fixtures")
	common := strings.TrimSpace(git(t, root, "rev-parse", "--git-common-dir"))
	if !filepath.IsAbs(common) {
		common = filepath.Join(root, common)
	}
	adapter := New(LocalHashEmbedder{})
	if _, err := adapter.Sync(context.Background(), root, common, orchestrationconfig.Default().Memory); err != nil {
		t.Fatal(err)
	}
	matches, err := adapter.Query(context.Background(), common, "commit identity", 5)
	if err != nil || len(matches) == 0 || matches[0].Node.Name != "ResolveCommitIdentity" {
		t.Fatalf("expected ResolveCommitIdentity first, got matches=%#v err=%v", matches, err)
	}
	snakeMatches, err := adapter.Query(context.Background(), common, "rate limit budget", 5)
	if err != nil || len(snakeMatches) == 0 || snakeMatches[0].Node.Path != "internal/quota/rate_limit_budget.go" {
		t.Fatalf("expected rate_limit_budget.go first, got matches=%#v err=%v", snakeMatches, err)
	}
}

func TestIncrementalSyncReusesCachedVectorsAndRebuildInvalidates(t *testing.T) {
	root := gitRepository(t)
	write(t, root, "worker.go", "package worker\nfunc DispatchTask() {}\n")
	git(t, root, "add", "worker.go")
	git(t, root, "-c", "user.name=L7", "-c", "user.email=l7@example.invalid", "commit", "-q", "-m", "worker")
	common := strings.TrimSpace(git(t, root, "rev-parse", "--git-common-dir"))
	if !filepath.IsAbs(common) {
		common = filepath.Join(root, common)
	}
	counter := &countingEmbedder{}
	adapter := NewWith(nil, nil, counter, func() time.Time { return time.Date(2026, 8, 31, 0, 0, 0, 0, time.UTC) })
	graph, err := adapter.Sync(context.Background(), root, common, orchestrationconfig.Default().Memory)
	if err != nil || counter.calls != 1 || graph.EmbeddingProvider != "counting_test_embedder" {
		t.Fatalf("initial sync: calls=%d graph=%#v err=%v", counter.calls, graph, err)
	}
	if _, err := adapter.Sync(context.Background(), root, common, orchestrationconfig.Default().Memory); err != nil {
		t.Fatal(err)
	}
	if counter.calls != 1 {
		t.Fatalf("expected cached vectors to skip embedder on unchanged sync, got %d calls", counter.calls)
	}
	if _, err := adapter.SyncWithOptions(context.Background(), root, common, orchestrationconfig.Default().Memory, SyncOptions{Rebuild: true}); err != nil {
		t.Fatal(err)
	}
	if counter.calls != 2 {
		t.Fatalf("expected --rebuild to recompute vectors, got %d calls", counter.calls)
	}
}

func TestFallbackEmbedderUsesLocalHashWhenPrimaryUnavailable(t *testing.T) {
	root := gitRepository(t)
	write(t, root, "router.go", "package router\nfunc SelectProviderRoute() {}\n")
	git(t, root, "add", "router.go")
	git(t, root, "-c", "user.name=L7", "-c", "user.email=l7@example.invalid", "commit", "-q", "-m", "router")
	common := strings.TrimSpace(git(t, root, "rev-parse", "--git-common-dir"))
	if !filepath.IsAbs(common) {
		common = filepath.Join(root, common)
	}
	embedder := NewFallbackEmbedder(failingEmbedder{}, LocalHashEmbedder{})
	adapter := New(embedder)
	graph, err := adapter.Sync(context.Background(), root, common, orchestrationconfig.Default().Memory)
	if err != nil {
		t.Fatal(err)
	}
	if graph.EmbeddingProvider != "local_lexical_vector" || graph.EmbeddingDimension != localEmbedDimension {
		t.Fatalf("unexpected fallback metadata: provider=%q dim=%d", graph.EmbeddingProvider, graph.EmbeddingDimension)
	}
	matches, err := adapter.Query(context.Background(), common, "provider route", 5)
	if err != nil || len(matches) == 0 || matches[0].Node.Path != "router.go" {
		t.Fatalf("fallback query failed: matches=%#v err=%v", matches, err)
	}
}

func TestAppleEmbedderBatchesLargeInputs(t *testing.T) {
	var batchSizes []int
	embedder := NewAppleEmbedderWith(
		func(name string) (processadapter.Executable, error) {
			return processadapter.Executable{Path: "/usr/local/bin/" + name, Digest: strings.Repeat("a", 64)}, nil
		},
		func(_ context.Context, req processadapter.Request) (processadapter.Result, error) {
			var payload struct {
				Schema int      `json:"schema"`
				Texts  []string `json:"texts"`
			}
			if err := json.Unmarshal(req.Input, &payload); err != nil {
				t.Fatalf("invalid request json: %v", err)
			}
			batchSizes = append(batchSizes, len(payload.Texts))
			vectors := make([][]float32, len(payload.Texts))
			for i := range vectors {
				vectors[i] = []float32{1, 0}
			}
			out, err := json.Marshal(map[string]any{
				"schema":    1,
				"revision":  3,
				"dimension": 2,
				"vectors":   vectors,
			})
			if err != nil {
				t.Fatal(err)
			}
			return processadapter.Result{ExitCode: 0, Stdout: out}, nil
		},
	)
	texts := make([]string, 300)
	for i := range texts {
		texts[i] = fmt.Sprintf("symbol_%d path/file_%d.go", i, i)
	}
	rev, dim, vectors, err := embedder.Embed(context.Background(), texts)
	if err != nil {
		t.Fatalf("batch embed failed: %v", err)
	}
	if rev != 3 || dim != 2 || len(vectors) != 300 {
		t.Fatalf("rev=%d dim=%d len=%d", rev, dim, len(vectors))
	}
	if len(batchSizes) != 3 || batchSizes[0] != 128 || batchSizes[1] != 128 || batchSizes[2] != 44 {
		t.Fatalf("unexpected batch sizes: %v", batchSizes)
	}
}

func gitRepository(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, root, "init", "-q")
	write(t, root, "README.md", "memory fixture\n")
	git(t, root, "add", "README.md")
	git(t, root, "-c", "user.name=L7", "-c", "user.email=l7@example.invalid", "commit", "-q", "-m", "initial")
	return root
}
func write(t *testing.T, root, relative, value string) {
	t.Helper()
	path := filepath.Join(root, relative)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
}
func git(t *testing.T, root string, arguments ...string) string {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", root}, arguments...)...)
	command.Env = append(os.Environ(), "LC_ALL=C", "GIT_TERMINAL_PROMPT=0")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", arguments, err, output)
	}
	return string(output)
}
