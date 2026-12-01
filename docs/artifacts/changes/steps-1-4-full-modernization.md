# Steps 1–4 End-to-End Stabilization, Provider Parity, Consolidation, and Modernization — Change Brief

| Field | Value |
|---|---|
| Change ID | `steps-1-4-full-modernization` |
| Risk tier | `3` — touches protected control paths (`AGENTS.md`, `.github/workflows/`, `cmd/l7pack/`, `harness/`, `internal/harness/`, `Makefile`, `references/WORKFLOW.md`, `scripts/`, `skills/`) |
| Status | implemented locally; awaiting owner review |
| Base commit | `b931a2faaa6578b9c639f814bd26cdb79208f247` |
| Accountable owner | `addressanup` |
| Assurance | `solo`; truthful self-review, no independent audit |
| Authority | repository-local reversible changes; no push, release, or deployment effect |

## Problem

End-to-end codebase assessment identified four phases of correctness, security, provider-parity, reliability, structural-bloat, and cross-platform upgrades:

1. **Step 1 (Emergency Stabilization):** crew `NO_GO` infinite review loop, Claude 4 KiB CLI argument prompt cap, overlapping crew write scope across paused/needs-decision states, case-sensitive macOS APFS protected-path checks, `plugininstall` journal/state crash window, `scripts/l7-bootstrap.sh` quoting/TLS/umask/foreign-link hardening, `buildcontrol`/`policy.yml` ordering and attribution bugs, and CLI/skill doc drift.
2. **Step 2 (Provider Parity, Routing, Daily-Driver Reliability, and MCP `2025-11-25`):** OpenAI Responses stateless history + strict role-filtered schemas + proxy + catalog admission, Anthropic Messages `max_tokens: 16384` + effort mapping + SSE `text_delta`, reviewer committed-diff and read-only repo access, quota/capability-aware routing and CLI/MCP route flags, shared-lock supervisor probing and stale PID cleanup, `~/.gitconfig` author identity + failed-commit index rollback, developer env allowlist, `gh auth status --hostname` + Merge Queue handling, and concurrent MCP `tools/call` with `notifications/cancelled`, `annotations`, and `outputSchema`.
3. **Step 3 (Cut Dead Weight & Consolidate):** ~18.5k net lines of unreferenced Wave 2 scaffold (`internal/evaluator`, `internal/render`), superseded Wave 2 CLI lifecycle engine and adapters (`authority`, `ci`, `config`, `codex`, `provider`, legacy `claude`/`state`/`app`), duplicate `l7 headless` engine (`adapter/headless`, duplicate loop in `headlessworker/executor.go`, `l7-headless` skill, `l7_v1_headless` MCP tool) consolidated into `l7 crew`, and superseded 1,813-line `.github/workflows/unsigned-prerelease.yml`.
4. **Step 4 (Cross-Platform Linux, Upgraded Memory Search, Deep `l7 cyber`, Programmatic Foundation Gate, and Signed Release Workflow):**
   - Cross-platform `linux/amd64` and `linux/arm64` CLI builds and import-closure checks (`Makefile`), Linux Freedesktop `secret-tool` credential lookup (`adapter/gateway`), and zero-dependency pure-Go `LocalHashEmbedder` + thread-safe `FallbackEmbedder`/`DefaultEmbedder()` (`adapter/memory`).
   - Upgraded codebase memory (`adapter/memory`): kernel `flock`-backed `syncLock`, code-aware camelCase/snake_case tokenizer (`codeTerms`), BM25 IDF + name/path boosted hybrid ranking, positive-only cosine similarity, incremental vector caching keyed by `(NodeID, TextDigest)` with `--rebuild` invalidation, and batched `AppleEmbedder`.
   - Real `l7 cyber` security scanner depth (`adapter/cyber`): Go `go/ast` analyzer (`ast_go.go`), regex secret detection, language-scoped JS/TS/Python SAST rules, GitHub Actions security checks (fixing pinned action inline-comment false positives plus script injection, `write-all`, and `pull_request_target` checks), optional offline local `gosec` integration with `(path, line, cwe)` deduplication, and truthful `Report.Coverage`.
   - Machine-verified six-step `l7-next` foundation gate (`cmd/l7/foundation.go`) surfaced in `l7 onboard --status` / `l7_v1_onboard` and documented in `skills/l7-next/SKILL.md`.
   - Dedicated opt-in `.github/workflows/release-signed.yml` for Apple Developer ID signing + notarization + Linux CLI tarballs, preserving `.github/workflows/release.yml` intact.

## Scope

Apply Steps 1–4 cleanly in the repository while keeping zero new external Go modules (`GOPROXY=off`, `go mod verify`, `go mod tidy -diff`), `l7 --version --json` (Schema 4), all active v1 commands (`onboard`, `providers`, `route`, `sync`, `cyber`, `crew`, `mcp`, `plugin`), `make l7-import-closure-check`, `make distribution-check`, `make stable-release-preflight-check`, and `make cli-reproducible` green, and preserving historical `docs/artifacts/`, `plugins/level7-dev-loop/`, and `.github/workflows/release.yml`.

## Exact implementation file set

Add:

- `.github/workflows/release-signed.yml`
- `cmd/l7/foundation.go`
- `cmd/l7/foundation_test.go`
- `docs/artifacts/changes/steps-1-4-full-modernization.md`
- `internal/l7/adapter/cyber/ast_go.go`
- `internal/l7/adapter/memory/local_embedder.go`
- `internal/l7/adapter/plugininstall/journal_order_test.go`

Modify:

- `.github/workflows/policy.yml`
- `AGENTS.md`
- `Makefile`
- `README.md`
- `cmd/l7/crew_deliver.go`
- `cmd/l7/crew_deliver_test.go`
- `cmd/l7/main.go`
- `cmd/l7/main_test.go`
- `cmd/l7/mcp_server.go`
- `cmd/l7/mcp_server_test.go`
- `cmd/l7/orchestration_cli.go`
- `cmd/l7pack/main.go`
- `harness/import-boundaries.tsv`
- `internal/harness/buildcontrol/git.go`
- `internal/harness/buildcontrol/load.go`
- `internal/harness/buildcontrol/policy.go`
- `internal/harness/buildcontrol/policy_test.go`
- `internal/harness/v1candidate/main.go`
- `internal/l7/adapter/claude/adapter_test.go`
- `internal/l7/adapter/claude/worker.go`
- `internal/l7/adapter/crew/store.go`
- `internal/l7/adapter/crew/supervisor.go`
- `internal/l7/adapter/crew/supervisor_test.go`
- `internal/l7/adapter/cyber/cyber.go`
- `internal/l7/adapter/cyber/cyber_test.go`
- `internal/l7/adapter/discovery/discovery.go`
- `internal/l7/adapter/forge/forge.go`
- `internal/l7/adapter/forge/forge_test.go`
- `internal/l7/adapter/forge/forgetest/forgetest.go`
- `internal/l7/adapter/gateway/client.go`
- `internal/l7/adapter/gateway/gateway_test.go`
- `internal/l7/adapter/gateway/worker.go`
- `internal/l7/adapter/git/commit.go`
- `internal/l7/adapter/git/commit_test.go`
- `internal/l7/adapter/headlessworker/crew.go`
- `internal/l7/adapter/headlessworker/crew_deliver.go`
- `internal/l7/adapter/headlessworker/crew_deliver_test.go`
- `internal/l7/adapter/headlessworker/crew_test.go`
- `internal/l7/adapter/headlessworker/executor.go`
- `internal/l7/adapter/headlessworker/executor_test.go`
- `internal/l7/adapter/localfile/file.go`
- `internal/l7/adapter/memory/apple.go`
- `internal/l7/adapter/memory/memory.go`
- `internal/l7/adapter/memory/memory_test.go`
- `internal/l7/adapter/pluginhost/host.go`
- `internal/l7/adapter/plugininstall/manager.go`
- `internal/l7/adapter/plugininstall/operations.go`
- `internal/l7/adapter/process/process.go`
- `internal/l7/adapter/process/process_test.go`
- `internal/l7/adapter/toolbroker/broker.go`
- `internal/l7/adapter/toolbroker/broker_test.go`
- `internal/l7/app/app.go`
- `internal/l7/app/app_test.go`
- `internal/l7/domain/crew.go`
- `internal/l7/domain/crew_test.go`
- `internal/l7/domain/execution.go`
- `internal/l7/domain/execution_test.go`
- `internal/l7/domain/lifecycle.go`
- `internal/l7/domain/lifecycle_test.go`
- `internal/l7/domain/orchestration.go`
- `internal/l7/domain/readiness.go`
- `internal/l7/domain/readiness_test.go`
- `internal/l7/domain/result.go`
- `internal/l7/domain/result_test.go`
- `internal/l7/domain/routing.go`
- `internal/l7/domain/routing_test.go`
- `internal/l7/presentation/output.go`
- `internal/l7/presentation/output_test.go`
- `references/WORKFLOW.md`
- `scripts/harness/check-import-boundaries.sh`
- `scripts/harness/check-l7-bootstrap.sh`
- `scripts/harness/check-l7-fuzz.sh`
- `scripts/l7-bootstrap.sh`
- `skills/l7-crew/SKILL.md`
- `skills/l7-cyber/SKILL.md`
- `skills/l7-next/SKILL.md`

Delete:

- `.github/workflows/unsigned-prerelease.yml`
- `cmd/l7/actual_host_test.go`
- `cmd/l7/execution_test.go`
- `cmd/l7/readiness_test.go`
- `internal/evaluator/coverage.go`
- `internal/evaluator/coverage_test.go`
- `internal/evaluator/doc.go`
- `internal/evaluator/grade.go`
- `internal/evaluator/grade_test.go`
- `internal/evaluator/model.go`
- `internal/evaluator/validate.go`
- `internal/evaluator/validate_test.go`
- `internal/l7/adapter/authority/approval.go`
- `internal/l7/adapter/authority/approval_test.go`
- `internal/l7/adapter/authority/confirmation.go`
- `internal/l7/adapter/authority/confirmation_test.go`
- `internal/l7/adapter/ci/envelope.go`
- `internal/l7/adapter/ci/envelope_test.go`
- `internal/l7/adapter/claude/actual_host_test.go`
- `internal/l7/adapter/claude/adapter.go`
- `internal/l7/adapter/claude/qualification_actual_host_test.go`
- `internal/l7/adapter/claude/qualification_test.go`
- `internal/l7/adapter/codex/actual_host_test.go`
- `internal/l7/adapter/codex/adapter.go`
- `internal/l7/adapter/codex/adapter_test.go`
- `internal/l7/adapter/codex/qualification_actual_host_test.go`
- `internal/l7/adapter/codex/qualification_test.go`
- `internal/l7/adapter/config/brief.go`
- `internal/l7/adapter/config/brief_test.go`
- `internal/l7/adapter/config/config.go`
- `internal/l7/adapter/config/config_test.go`
- `internal/l7/adapter/headless/headless.go`
- `internal/l7/adapter/headless/headless_test.go`
- `internal/l7/adapter/provider/contract.go`
- `internal/l7/adapter/provider/contract_test.go`
- `internal/l7/adapter/state/evidence.go`
- `internal/l7/adapter/state/evidence_test.go`
- `internal/l7/adapter/state/readiness.go`
- `internal/l7/adapter/state/readiness_test.go`
- `internal/l7/adapter/state/store.go`
- `internal/l7/adapter/state/store_test.go`
- `internal/l7/app/execution.go`
- `internal/l7/app/execution_test.go`
- `internal/l7/app/lifecycle.go`
- `internal/l7/app/lifecycle_test.go`
- `internal/l7/app/readiness.go`
- `internal/l7/app/readiness_test.go`
- `internal/render/compile.go`
- `internal/render/compile_test.go`
- `internal/render/decode.go`
- `internal/render/decode_test.go`
- `internal/render/doc.go`
- `internal/render/model.go`
- `internal/render/validate.go`
- `internal/render/validate_test.go`
- `scripts/harness/check-foundation-scope.sh`
- `skills/l7-headless/SKILL.md`

## Acceptance criteria

1. All Step 1, Step 2, and Step 3 regressions and consolidations remain verified.
2. `make cli-cross-build` builds deterministic `darwin/arm64`, `darwin/amd64`, `linux/arm64`, and `linux/amd64` `l7` executables; `l7-import-closure-check` verifies both macOS and Linux targets.
3. Codebase memory works cross-platform with `LocalHashEmbedder` fallback, BM25 + camelCase/snake_case ranking, kernel `flock` locking, incremental vector reuse, `--rebuild` invalidation, and batched `AppleEmbedder`.
4. `l7 cyber` performs Go `go/ast` SAST, expanded secret/JS/Python/GitHub Actions analysis, optional offline `gosec` ingestion with deduplication, and truthful `Report.Coverage`.
5. `l7 onboard --status` surfaces machine-verified six-step foundation status (`foundation.gate`, `foundation.complete`, `foundation.first_incomplete`, and per-step file checks) for `l7-next`.
6. `.github/workflows/release-signed.yml` defines Developer ID signing, Apple notarization, and Linux tarballs cleanly without altering `.github/workflows/release.yml`, keeping all 19 `make stable-release-preflight-check` tests green.
7. `make technical-lint`, `make typecheck`, `make cli-actual-host-compile`, `make cli-cross-build`, `make l7-bootstrap-check`, `make distribution-check`, `make stable-release-preflight-check`, `make reproducible`, `make cli-reproducible`, and `-race` tests across all offline-testable packages pass.

## Risks and mitigations

- Existing `.l7/orchestration.json` files containing `"headless": false` continue to decode cleanly (`orchestrationconfig.Features.Headless` preserved).
- `plugins/level7-dev-loop/`, `internal/harness/distribution/`, `.github/workflows/release.yml`, and historical `docs/artifacts/` records remain untouched.
- `.github/workflows/release-signed.yml` has not been executed live against Apple signing/notarization services (requires owner's Apple Developer ID & App Store Connect secrets in the `signed-release` GitHub Environment); live signing/notarization remains `NOT_RUN` until dispatched.

## Rollback

Revert modified/deleted tracked files with `git checkout -- .` and remove the seven added files listed above.
