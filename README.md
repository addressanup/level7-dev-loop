# Level 7 Dev Loop — multi-host AI development orchestration

**Level 7 Dev Loop v1 is a local-first orchestration engine for Codex, Claude
Code, and explicitly configured OpenAI Responses- or Anthropic
Messages-compatible gateways.** It discovers authenticated hosts, routes work
by verified capability and effort, maintains private codebase memory, performs
bounded security audits, and can execute durable feature waves before stopping
at the release boundary.

> **Release boundary:** Stable `v1.1.0` (like `v1.0.0` before it) is
> **UNSIGNED, NOT NOTARIZED**, and published under explicit owner waivers made
> again for this version. Protected holdout evaluation and exact-asset provider
> trials are **NOT_RUN**; formal support is **WITHHELD**. macOS Gatekeeper may
> block the binaries. Checksums and GitHub attestations verify bytes and
> provenance, not Apple publisher identity or product qualification. Never
> disable Gatekeeper globally. The immutable `v1.0.0` release, `v1.0.0-dev`
> prerelease, and skills-only `v0.1.1` rollback are unchanged.

You describe the outcome. Level 7 keeps ordinary, reversible repository work
moving—and asks for your judgment only when it reaches a decision or effect
that genuinely needs you.

[Install Level 7](#install-level-7) ·
[Update, inspect, roll back, remove](#update-inspect-roll-back-or-remove) ·
[Manual verification](#manual-verification-and-installation) ·
[See how it works](#how-level-7-works) ·
[Explore the skills](#the-16-level-7-skills) ·
[Read the FAQ](#frequently-asked-questions)

<p align="center">
  <picture>
    <source media="(max-width: 640px)" srcset="docs/assets/level7-dev-loop-overview-mobile.svg">
    <img src="docs/assets/level7-dev-loop-overview.svg" width="100%" alt="Level 7 moves one development intent through inspection, implementation, testing, repair, self-review, and handoff, adding process only as risk increases.">
  </picture>
</p>

> **The short version:** most v1 users start with `l7-onboard`, which inspects
> the project without mutation. The preserved v0.1.1 rollback package starts
> with `l7-next`.

## v1 orchestration

The v1 CLI cross-compiles cleanly for macOS (`darwin/arm64`, `darwin/amd64`)
and Linux (`linux/arm64`, `linux/amd64`) via `make cli-cross-build`. On Linux
(or whenever the optional macOS `l7-embed` helper is absent), codebase memory
automatically falls back to a deterministic zero-dependency local vector
embedder (`local_lexical_vector`), and keychain gateway credentials resolve via
Freedesktop `secret-tool` instead of macOS `security`. Formal support for the
`v1.0.0-dev` and `v1.1.0` unsigned packages remains `WITHHELD`. The canonical
entry points are:

```text
l7 onboard --status|--apply
l7 providers list|probe
l7 route explain
l7 sync --incremental|--rebuild|--query <text>
l7 cyber [--active] [--export markdown|json]
l7 cyber remediate --report <id>
l7 crew plan|start|status|wait|watch|view|decisions|answer|attach|release|merge|resume|cancel
l7 plugin install|update|status|rollback|uninstall
l7 mcp
```

All new features are default OFF in the strict tracked
`.l7/orchestration.json`. `l7 onboard --apply` is the only onboarding action
that creates or updates that policy. Credentials are references to environment
variables or macOS Keychain entries only; secret values are never accepted in
configuration or intentionally persisted to logs, memory, findings,
checkpoints, or handoffs.

Private derived state stays Git-bound and uncommitted by default:

- `.git/l7/memory` holds content-addressed graph segments and derived indexes;
- `.git/l7/security` holds complete Cyber evidence;
- `.git/l7/crew` holds crew plans, task checkpoints, decisions, scout reports,
  and task worktrees;
- `.git/l7/orchestration` holds provider snapshots and explainable routes.

`l7 crew` runs single-task or parallel autonomous work and is default OFF behind
`features.crew`. You talk to one liaison (`l7-crew`), which plans `ship` and
`scout` tasks and asks for one approval of the exact plan digest. Up to four
workers then run at once, each in its own worktree. Level 7 runs every ship
task's checks and returns failures to the same worker session for repair. A
different model must return GO before a candidate merges, and merges into the
local target branch happen one at a time, rebasing and re-checking when the
target has moved. Rebase conflicts and other blockers become decisions for
you. `l7 crew start` launches one background supervisor process per
repository; it exits when no task can progress, and `l7 crew cancel` stops it.
`l7 crew watch` shows a live board, and `l7 crew view` opens it in tmux with
a shell in each task's worktree. `l7 crew attach --task <id>` stops one worker
and gives you the provider's own resume command for its session; `l7 crew
release` hands the task back, and your changes face the same checks and
review. Level 7 stores no transcript of its own.

With `features.crew_pr` also on, `l7 crew plan --deliver pr` delivers each
ship task as a pull request instead. The task starts from the latest remote
base. After its checks and review, Level 7 pushes its own `l7/tasks/*` branch
and opens a pull request into the branch you planned from, with the handoff
as its description. The supervisor tracks the pull request's checks, and a
failed check becomes a decision whose retry repairs the change and pushes a
new commit. Nothing merges until you run `l7 crew merge --task <id> --head
<sha> --confirm`, which refuses unless every check passed at that head. Git
and `gh` use your own login. The crew never releases or deploys.

## Quick start

### Install Level 7

Prerequisites: macOS 13+ on Apple Silicon or Intel, the Codex CLI and/or
Claude Code you already use, and `curl`, `unzip`, `jq`, and the GitHub CLI
(`gh` 2.67.0 or newer; no GitHub login is needed). Nothing installs hosts,
package managers, or dependencies for you.

Download the one-time bootstrap script, read it, then run it for the hosts you
use. It installs a verified `l7` into `~/.local/share/level7` with a link at
`~/.local/bin/l7`, then that same `l7` installs the plugin:

```sh
curl -fsSLO https://raw.githubusercontent.com/addressanup/level7-dev-loop/main/scripts/l7-bootstrap.sh
less l7-bootstrap.sh
sh l7-bootstrap.sh --host codex --host claude --accept-unsigned --accept-unqualified
```

Every byte is verified before it is executed or registered: the release
manifest, `SHA256SUMS`, the host archive, and the extracted CLI are bound by
SHA-256 and by GitHub artifact attestations (`gh attestation verify --bundle`)
to `addressanup/level7-dev-loop`, its release workflow, `refs/heads/main`, and
the exact source commit. The two `--accept-*` flags are required because
every current release is unsigned, not notarized, and formally unsupported; the script and
the CLI name them when they are missing and never waive them for `--yes`.
No `sudo`, shell startup edits, Gatekeeper changes, telemetry, or background
process are involved. Start a new Codex task or Claude Code session (or run
`/reload-plugins`) before using the plugin.

### Update, inspect, roll back, or remove

```sh
l7 plugin update --all --accept-unsigned --accept-unqualified
l7 plugin update --host codex    # or update just one host
l7 plugin status                 # offline
l7 plugin status --check         # also queries the newest releases
l7 plugin rollback --host claude # offline; restores the retained version
l7 plugin uninstall --host codex --yes
```

`update --all` updates only hosts you installed into earlier, skips pinned
hosts, and is a no-op when a host is already current. Each release lands in a
new immutable directory under `~/.local/share/level7/plugin/versions/`; the
previous verified version is retained, so `rollback` needs no network. Stable
is the default channel: prereleases need `--channel prerelease`, an exact
version needs `--version`, and a downgrade needs `--allow-downgrade`. Set
`L7_HOME` or `L7_BIN_DIR` before the bootstrap to change the prefix.

| Option | Commands | Effect |
|---|---|---|
| `--host codex\|claude` | install, update, rollback, uninstall | select the host (`update` also accepts `--all`) |
| `--channel prerelease` | install, update | opt out of the default stable channel |
| `--version X.Y.Z` | install, update | pin an exact version |
| `--unpin` | update | drop a pinned version |
| `--allow-downgrade` | update | permit moving to an older version |
| `--accept-unsigned` | install, update | accept unsigned, unnotarized binaries |
| `--accept-unqualified` | install, update | accept a release whose support is withheld |
| `--dry-run` | install, update, rollback, uninstall | verify and report without changing anything |
| `--yes` | uninstall | skip the confirmation prompt |
| `--check` | status | also query the newest releases over the network |
| `--json` | every command | machine-readable output |

Run `l7 plugin --help` for the complete contract.

### Evaluate v1.0.0-dev (existing prerelease)

The previous v1 package remains the immutable, explicitly unsigned and unnotarized
[`v1.0.0-dev` prerelease](https://github.com/addressanup/level7-dev-loop/releases/tag/v1.0.0-dev).
Gatekeeper may block its binaries, formal support is `WITHHELD`, and it must
not replace an existing Level 7 installation. Actual provider/model execution
is `NOT_RUN` and is not implied by package installation.

Install the GitHub CLI and `jq`, then download only the four attached release
assets into a new disposable root and verify their checksums and attestations:

```sh
evaluation_root="$HOME/.local/share/level7/evaluations/v1.0.0-dev"
test ! -e "$evaluation_root"
mkdir -p "$evaluation_root/assets" "$evaluation_root/codex" "$evaluation_root/claude"

gh release download v1.0.0-dev \
  --repo addressanup/level7-dev-loop \
  --dir "$evaluation_root/assets"

(cd "$evaluation_root/assets" && shasum -a 256 -c SHA256SUMS)

candidate_commit=$(jq -er .candidate.commit \
  "$evaluation_root/assets/UNSIGNED-PRERELEASE-MANIFEST.json")
for asset in "$evaluation_root"/assets/*; do
  gh attestation verify "$asset" \
    --repo addressanup/level7-dev-loop \
    --signer-workflow addressanup/level7-dev-loop/.github/workflows/unsigned-prerelease.yml \
    --signer-digest "$candidate_commit" \
    --source-ref refs/heads/main \
    --source-digest "$candidate_commit"
done

ditto -x -k \
  "$evaluation_root/assets/level7-dev-loop-1.0.0-dev-codex.zip" \
  "$evaluation_root/codex"
ditto -x -k \
  "$evaluation_root/assets/level7-dev-loop-1.0.0-dev-claude.zip" \
  "$evaluation_root/claude"
```

Review `UNSIGNED-PRERELEASE-MANIFEST.json` and accept the unsigned evaluation
boundary before registering either extracted package with its host.

#### Codex

```sh
codex plugin marketplace add "$evaluation_root/codex"
codex plugin add level7-dev-loop@level7-engineering-v1
```

Start a new Codex task and give it one objective:

```text
$l7-next Fix the flaky checkout test, verify the repair, and hand back a clean diff.
```

#### Claude Code

```sh
claude plugin marketplace add "$evaluation_root/claude" --scope user
claude plugin install level7-dev-loop@level7-engineering-v1 --scope user
```

Start a new Claude Code session—or run `/reload-plugins`—then give it one
objective:

```text
/level7-dev-loop:l7-next Add CSV export, test it, and prepare the change for review.
```

**Why are there two installation commands?** The first registers the verified,
host-specific local catalog from the extracted archive. The second installs
Level 7 from that catalog. Both hosts keep marketplace registration and plugin
installation as separate actions; the catalog resolves only to its own
extracted package root.

GitHub-generated source archives are not installable packages. If Gatekeeper
refuses a binary, stop; never disable Gatekeeper globally. Follow the complete
[`v1.0.0-dev` verification, evaluation, and removal instructions](https://github.com/addressanup/level7-dev-loop/blob/v1.0.0-dev/docs/releases/v1.0.0-dev.md),
including residue checks and cleanup after evaluation.

### Manual verification and installation

The immutable `v1.1.0` release is **UNSIGNED and NOT NOTARIZED** by owner
choice; protected holdout evaluation and exact-asset provider qualification are
`NOT_RUN`, and formal support is `WITHHELD`. Stable channel does not imply Apple
trust or product qualification. Users requiring Developer ID identity or normal
Gatekeeper trust should not install these binaries.

If you prefer not to use `l7 plugin`, install `gh` and `jq`, choose a new
disposable directory, then verify all four attached assets by hand before
extracting or registering either local marketplace:

```sh
release_root="$HOME/.local/share/level7/evaluations/v1.1.0"
test ! -e "$release_root"
mkdir -p "$release_root/assets" "$release_root/codex" "$release_root/claude"
gh release download v1.1.0 --repo addressanup/level7-dev-loop --dir "$release_root/assets"
(cd "$release_root/assets" && shasum -a 256 -c SHA256SUMS)
candidate_commit=$(jq -er .candidate.commit "$release_root/assets/RELEASE-MANIFEST.json")
for asset in "$release_root"/assets/*; do
  gh attestation verify "$asset" --repo addressanup/level7-dev-loop \
    --signer-workflow addressanup/level7-dev-loop/.github/workflows/release.yml \
    --signer-digest "$candidate_commit" \
    --source-ref refs/heads/main --source-digest "$candidate_commit"
done
jq -e '.policy == "owner-authorized-unsigned-stable-v1" and
  .artifact_state == "unsigned-unnotarized-prepared" and
  .qualification.developer_id_signing == "NOT_RUN" and
  .qualification.apple_notarization == "NOT_RUN" and
  .qualification.formal_support == "WITHHELD"' "$release_root/assets/RELEASE-MANIFEST.json"
ditto -x -k "$release_root/assets/level7-dev-loop-1.1.0-codex.zip" "$release_root/codex"
ditto -x -k "$release_root/assets/level7-dev-loop-1.1.0-claude.zip" "$release_root/claude"
```

Review the manifest's four `WAIVED` gates and accept this lower-assurance
boundary deliberately before using the Codex or Claude local-marketplace
commands above with these extraction paths. Keep the extraction root. Stop
on any integrity or Gatekeeper failure; never disable Gatekeeper globally.
Do not overwrite an installation, rename the old prerelease, or substitute
GitHub-generated source archives. Use the documented removal lifecycle.

### What happens next?

```text
You:      "Add keyboard navigation to the command palette."

Level 7:  foundation check → inspect → implement → test → repair → self-review → handoff

You:      Review the finished result—or step in earlier only if a material
          decision or external effect needs your authority.
```

No skill-selection quiz. No approval prompt between ordinary development
steps. No fake independent reviewer for a solo project. If the product
foundation is incomplete, Level 7 completes it before anything else; see
[Foundation first](#foundation-first).

## Why developers use Level 7

Coding agents are capable of much more than producing a patch. The frustrating
part is keeping the whole software development lifecycle moving: understanding
the repository, choosing a sensible scope, running the right tests, repairing
failures, reviewing the diff, and knowing when to stop.

Level 7 gives Codex and Claude Code a practical development conductor:

| Common friction | What Level 7 changes |
|---|---|
| “Which skill should I run next?” | `l7-next` routes through specialized skills internally. |
| The agent stops after planning | One clear objective covers ordinary, reversible implementation work. |
| A test fails and becomes your problem | The agent is guided to repair in-scope failures and rerun checks. |
| Every change grows a process ceremony | Verification and documentation grow only with actual risk. |
| Solo work demands a fictional reviewer | Solo mode uses clearly labeled self-review and Git/CI evidence. |
| A real release or destructive action appears | Level 7 pauses at the effect boundary and asks one precise question. |

### Useful at every experience level

- **Newer developers** get a dependable order of operations and a clear
  explanation of what was changed, tested, and left open.
- **Solo developers** get momentum without manufactured approval chains or
  evidence-only commits.
- **Experienced engineers** get small diffs, repository-aware checks,
  compatibility thinking, rollback discipline, and truthful handoffs.
- **Teams** can opt into real owner and reviewer separation when those distinct
  people and controls actually exist.

## How Level 7 works

The default conductor, `l7-next`, takes ownership of the complete
repository-local loop:

1. **Confirm the foundation** before any repository change, and complete any
   missing foundation step first.
2. **Inspect** repository instructions, Git state, the current change, relevant
   code, tests, and CI—while preserving unrelated work.
3. **Define the smallest coherent result** that satisfies the objective.
4. **Classify actual risk** instead of treating every change like a release.
5. **Implement continuously** through ordinary, reversible local work.
6. **Test fast, then broad**: start with targeted checks, repair failures, and
   expand verification in proportion to the change.
7. **Self-review truthfully** for correctness, scope, security, data,
   compatibility, performance, accessibility, operations, and rollback where
   relevant.
8. **Hand off a review-ready result** with what changed, what passed, and any
   real limitation or next step.

### Foundation first

`l7-next` does not build on an undefined product. Before any repository change,
it checks the six `l7-greenfield` foundation steps in order:

| Step | Complete when the repository records |
|---|---|
| 1. Requirements | Problem, users, functional and non-functional requirements, constraints, measurable metrics, and risks |
| 2. Feature backlog | P0/P1/P2 features with dependencies, effort, and acceptance criteria |
| 3. Architecture | Three scored options, the selected design, and failure modes |
| 4. Technology selection | Scored candidates, the selected stack, compatibility, and pinned versions |
| 5. Harness | Layout, lint, type checks, tests, CI, logging, and README, with commands verified passing |
| 6. Orchestration plan | Waves, shared files, and parallelism limits |

Existing documents, code, and CI count as evidence, so an established
repository may already satisfy several steps. Progress is recorded in
`docs/foundation/README.md`. While any step is incomplete, every other change
waits—even a routine fix—and Level 7 resumes the foundation from the first
incomplete step. Invoking a specialized skill directly, such as `l7-ops` during
an incident, is not gated.

### It continues when it can—and pauses when it should

| Level 7 continues | Level 7 pauses |
|---|---|
| Reading code and repository instructions | A material product decision is genuinely unresolved |
| Editing files within the agreed objective | Required authority is missing |
| Running tests, linters, type checks, and builds | An external or credentialed action is required |
| Repairing in-scope failures | A destructive or irreversible effect is next |
| Reviewing the local diff | Deployment, publication, release, or protected-branch merge is next |

That boundary is the heart of the workflow: **less ceremony for reversible
engineering, more care for consequential effects.**

## Risk-proportionate engineering

Level 7 scales the process with impact—not anxiety.

| Tier | Typical work | Default evidence |
|---|---|---|
| **Tier 1 — routine** | Documentation, tests, refactors, cleanup, low-risk fixes | The task, code, relevant tests, clean diff, and self-review. No governance artifact. |
| **Tier 2 — product change** | Features, meaningful UX, public interfaces, persistence | One concise change brief, relevant verification, and self-review. |
| **Tier 3 — high risk or release** | Security, destructive behavior, material migrations, production effects, releases | One concise brief, stronger verification, rollback reasoning, and explicit authority at the real effect boundary. |

Solo assurance is the default. A repository can explicitly select team
assurance when it has genuinely distinct owner and reviewer identities. Level 7
never labels a self-review as independent.

## The 16 Level 7 skills

Most users start—and finish—with `l7-next`. The other skills are focused
execution lenses that the conductor can use internally or that you can invoke
directly for a specialized job.

| Skill | Best for |
|---|---|
| [`l7-next`](skills/l7-next/SKILL.md) | Confirming the foundation, then conducting one objective from inspection to tested handoff |
| [`l7-onboard`](skills/l7-onboard/SKILL.md) | Inspecting project/provider/memory state and naming the next executable transition |
| [`l7-sync`](skills/l7-sync/SKILL.md) | Building or querying private, Git-bound codebase memory |
| [`l7-cyber`](skills/l7-cyber/SKILL.md) | Running a read-only security audit or explicitly isolated active confirmation |
| [`l7-crew`](skills/l7-crew/SKILL.md) | Running single-task or parallel autonomous work through one liaison, with serialized local merges or pull requests (opt-in) |
| [`l7-build`](skills/l7-build/SKILL.md) | Implementing one bounded feature or fix |
| [`l7-change`](skills/l7-change/SKILL.md) | Changing a live product while preserving contracts, data, and SLOs |
| [`l7-review`](skills/l7-review/SKILL.md) | Reviewing an existing implementation with targeted checks |
| [`l7-release`](skills/l7-release/SKILL.md) | Evaluating a real release boundary or opt-in team assurance |
| [`l7-deploy`](skills/l7-deploy/SKILL.md) | Deploying an exact verified candidate with rollback and monitoring |
| [`l7-ops`](skills/l7-ops/SKILL.md) | Operating a live product from SLOs, incidents, feedback, and fixes |
| [`l7-greenfield`](skills/l7-greenfield/SKILL.md) | Assessing, starting, or resuming the six-step product foundation |
| [`l7-experience`](skills/l7-experience/SKILL.md) | Diagnosing and improving a working product's UX |
| [`l7-geometry`](skills/l7-geometry/SKILL.md) | Applying focused spacing, sizing, and alignment polish |
| [`l7-storybook`](skills/l7-storybook/SKILL.md) | Explaining multi-tenant behavior and unresolved product decisions |
| [`l7-constitution`](skills/l7-constitution/SKILL.md) | Loading Level 7's lean engineering rules explicitly |

In Codex, invoke a skill as `$l7-next`. In Claude Code, use the namespaced
form `/level7-dev-loop:l7-next`.

## Example prompts

Use ordinary language and describe the outcome you want:

```text
$l7-next Diagnose and fix the login redirect loop. Add a regression test and
hand back the smallest safe diff.
```

```text
$l7-next Add an accessible empty state to the invoices page. Test the relevant
states and verify the responsive layout.
```

```text
$l7-review Review the current branch for correctness, security, compatibility,
and missing tests. Report only evidenced issues.
```

```text
$l7-greenfield Take this product idea through the six-step foundation, then
build Wave 1.
```

```text
$l7-release Evaluate the exact release candidate, verify rollback, and give me
an evidence-based GO or NO-GO. Do not publish it.
```

For Claude Code, replace the Codex prefix with
`/level7-dev-loop:<skill-name>`.

## Permissions, privacy, and trust

Level 7 v1.1.0 contains 17 Markdown skills, a local MCP server, architecture-
specific Go executables, and an Apple Natural Language embedding helper. It
does not install a service, hook, background updater, telemetry client, host
setting, or credential broker; the network is used only when you run
`l7 plugin install`, `l7 plugin update`, or `l7 plugin status --check`, and
only against `github.com` over direct HTTPS (proxy settings are not used). All
orchestration features remain default OFF until
the tracked `.l7/orchestration.json` policy explicitly enables them.

Level 7 does not grant host permissions. Codex or Claude Code still controls
the available filesystem, Git, network, tool, model, and provider authority.
Optional gateway credentials are references to user-managed environment
variables or macOS Keychain items; Level 7 rejects secret values in policy and
does not intentionally persist them in logs, memory, findings, checkpoints, or
handoffs.

The plugin is **not a sandbox** and does not make agent actions risk-free. It
guides the host to preserve unrelated work, verify changes, and request explicit
authority before consequential effects; your host configuration remains the
actual enforcement boundary.

Gateway endpoint traffic is the only implicit network operation after explicit
provider configuration. Cyber active mode additionally requires a pinned
signed OCI image and an isolated Docker/OrbStack-compatible runtime; it fails
closed without isolation, uses a disposable tracked-file copy, runs non-root
with resource limits, and has no Internet or host sockets.

## Compatibility and current limits

v1.1.0 (and v1.0.0) targets macOS 13+ on arm64 and amd64. Both architectures receive offline
package, native CLI/MCP, upgrade, rollback, removal, and safety checks.
Apple Developer ID signing/notarization, protected holdout evaluation, separate
release operator/protected approval, and exact-archive Codex/Claude provider
trials are explicitly `WAIVED` by the owner for this stable release. Signing,
notarization, holdout, and provider evidence are `NOT_RUN`; formal support is
`WITHHELD`. Offline checks do not substitute for those missing observations.

That evidence does not imply support for a different host version, operating
system, architecture, archive, or provider configuration. GitHub's source ZIP
and tarball are never installable v1 packages. If verification, installation,
discovery, named invocation, provider execution, or cleanup fails, stop and
roll back; do not repeatedly retry or relax the gate.

The `v1.0.0-dev` prerelease has a deliberately narrower evidence boundary.
Both declared macOS architectures receive reproducible offline package and
native CLI/MCP validation, but publication records actual Codex and Claude
lifecycle behavior on only one declared package architecture. The other
architecture's actual-host lifecycle remains `NOT_RUN`; provider/model
execution remains `NOT_RUN`; formal support remains `WITHHELD`. Checksums and
GitHub attestations establish byte integrity and workflow provenance, not
Developer ID identity, Apple notarization, provider qualification, or support.

The unchanged [`v0.1.1` release](https://github.com/addressanup/level7-dev-loop/releases/tag/v0.1.1)
remains the skills-only rollback. Its conservative qualification boundary is
recorded separately in
[`distribution/compatibility.json`](distribution/compatibility.json).

## Update or roll back Level 7

`l7 plugin update --all` and `l7 plugin rollback --host <host>` perform the
steps below for you, under a lock and a journal that restores the previous
registration if anything fails; see
[Update, inspect, roll back, or remove](#update-inspect-roll-back-or-remove).
If you installed by hand instead, `l7 plugin install --host <host>` adopts
that registration without deleting the extraction you made.

Each v1 marketplace resolves to one retained, verified extraction root. When
changing versions by hand, remove the installed plugin and its marketplace,
verify and extract the replacement into a new versioned root, then reinstall.
Never overwrite an existing extraction or substitute GitHub source archives.

### Codex

```sh
codex plugin remove level7-dev-loop@level7-engineering-v1
codex plugin marketplace remove level7-engineering-v1
codex plugin marketplace add "/absolute/verified/path/to/the/new/codex/root"
codex plugin add level7-dev-loop@level7-engineering-v1
```

Start a new Codex task after installation.

### Claude Code

```sh
claude plugin uninstall level7-dev-loop@level7-engineering-v1 --scope user
claude plugin marketplace remove level7-engineering-v1 --scope user
claude plugin marketplace add "/absolute/verified/path/to/the/new/claude/root" --scope user
claude plugin install level7-dev-loop@level7-engineering-v1 --scope user
```

Start a new session or run `/reload-plugins`.

To roll back to the skills-only v0.1.1 package after removing v1, use the
preserved tag-pinned catalogs:

```sh
codex plugin marketplace add addressanup/level7-dev-loop --ref v0.1.1
codex plugin add level7-dev-loop@level7-engineering

claude plugin marketplace add addressanup/level7-dev-loop@v0.1.1 --scope user
claude plugin install level7-dev-loop@level7-engineering --scope user
```

## Uninstall

`l7 plugin uninstall --host <host> --yes` removes that host's registration and
the installation files no other host still references; the `l7` CLI, its
link, and `~/.local/share/level7` stay until you delete them. The equivalent
host commands are:

### Codex

```sh
codex plugin remove level7-dev-loop@level7-engineering-v1
codex plugin marketplace remove level7-engineering-v1
```

### Claude Code

```sh
claude plugin uninstall level7-dev-loop@level7-engineering-v1 --scope user
claude plugin marketplace remove level7-engineering-v1 --scope user
```

These commands remove the v1 plugin and marketplace registration. After both
succeed, the corresponding retained extraction can be moved to Trash. Private
v1 state, when present, is under the repository's Git common directory at
`.git/l7`; inspect it and remove only deliberately. Uninstall never removes a
repository, credentials, provider configuration, or unrelated host state.

## Troubleshooting

### `l7 plugin install` says the release requires explicit acceptance

Every current release is unsigned, not notarized, and formally unsupported.
Read the release notes, then rerun with `--accept-unsigned --accept-unqualified`.
`--yes` never stands in for those flags.

### `l7 plugin install` says gh is required or too old

Attestations are verified with the GitHub CLI: install `gh` 2.67.0 or newer
from <https://cli.github.com>. No GitHub login is needed; the bundles are
fetched from the public API and verified offline with `--bundle`.

### macOS refused to run the extracted `l7`

Stop. The binaries are unsigned and Gatekeeper may block them. Never disable
Gatekeeper globally or strip quarantine attributes; the installer registers
nothing when the executable does not run.

### `l7 plugin status` reports an incomplete transaction

An install or update was interrupted. The next `install`, `update`, `rollback`,
or `uninstall` first restores the previous verified registration, then
continues. Nothing is deleted while a transaction is journaled.

### The marketplace was added, but the plugin is not found

Confirm that you used the complete tag-pinned marketplace command for your
host, followed by the separate install command. Remove a partial registration
before trying again.

### The plugin is installed, but the skill is unavailable

Start a new Codex task. In Claude Code, start a new session or run
`/reload-plugins`, then use the namespaced skill form:
`/level7-dev-loop:l7-next`.

### My host version or operating system is different

The plugin may still load, but that environment is outside the current
qualification boundary. Check the
[compatibility record](distribution/compatibility.json) and
[open an issue](https://github.com/addressanup/level7-dev-loop/issues) with the
host version, operating system, architecture, command, and exact error.

## Frequently asked questions

### What is Level 7 Dev Loop?

The v1.1.0 distribution is a local-first multi-host orchestration engine with
17 workflow skills, a native CLI, and an MCP bridge. The unchanged v0.1.1
distribution remains available as a skills-only rollback.

### Is Level 7 another coding agent?

No. Level 7 guides the Codex or Claude Code agent you already use. It adds
workflow instructions, not another model, service, or runtime.

### Does Level 7 write code?

The host coding agent writes and edits code using its existing tools and
permissions. Level 7 tells that agent how to scope, implement, verify, repair,
review, and hand off the work.

### Does Level 7 replace tests, CI, or human review?

No. It guides the agent to use repository tests and CI as evidence. Human
review remains useful or required according to your team, repository, and risk.

### Does Level 7 need another API key?

Not for the native Codex or Claude Code adapters; Level 7 reuses their
user-managed logins and never becomes an identity broker. Optional API gateways
may reference a user-provided environment variable or macOS Keychain entry.
Level 7 never stores the referenced secret value.

### Can a beginner use Level 7?

Yes. Start with one concrete objective and `l7-next`. The workflow supplies a
clear sequence and asks for input only when it reaches a decision only you can
make or an action requiring your permission.

### Why did `l7-next` start with the foundation instead of my request?

The foundation gate holds every repository change until the six
`l7-greenfield` steps are complete. Level 7 reports which steps are complete,
partial, or missing, resumes from the first incomplete step, and returns to your
request once the foundation is complete. Steps already covered by existing
documents, code, or CI are reused rather than rewritten.

### Can a team use Level 7?

Yes. Solo assurance is the default, while trusted repository configuration can
opt into team assurance with genuinely distinct owner and reviewer identities.

### Why do Codex and Claude use different commands?

They are different plugin hosts with different native manifests, marketplace
commands, executable path contracts, and skill invocation syntax. Level 7
generates both v1 packages from the same 17 canonical skills and engine source.

### Is the `l7` Go CLI included?

Yes. The two v1 host packages include `l7` executables for macOS arm64 and
amd64 and launch MCP through `l7 mcp`; the bootstrap script places the same
verified executable on your PATH so `l7 plugin` can manage both hosts. The
`v1.0.0-dev` prerelease copies are
explicitly not Developer ID-signed or Apple-notarized and remain unsupported;
the stable `v1.1.0` and `v1.0.0` packages are also unsigned and unnotarized under
the owner's documented waivers, with formal support withheld. The v0.1.1 rollback package does not contain an
executable or MCP
server.

### Will Level 7 automatically push, merge, deploy, or publish?

Not from an ordinary implementation request. Those are external effect
boundaries, so Level 7 requires specific authority before the host performs
them.

## Development and contributing

### Stable release preparation

`make stable-release-preflight-check` runs offline regression tests, with no
forge access, signing, provider calls, or publication. It is part of `make ci`.
The manual stable workflow prepares and attests only. It checks exact squash
lineage, the tested PR tree, latest exact-head checks, post-merge checks, explicit
owner waivers, and one-shot candidate/run/artifact identity. The owner publisher
revalidates these plus live immutable-release settings before creating the
tag/draft and again immediately before publishing. A failed retained gate
stops; there is no retry or cleanup of remote state.

This is the owner's explicitly chosen **unsigned stable** policy, not the
previous signed/qualified policy. `L7_ACCOUNTABLE_OWNER` and
`L7_RELEASE_OPERATOR` must resolve to the actual user-owned repository's owner,
and `L7_ASSURANCE_MODE` must be `solo`. No independent audit is claimed.
The four waived gates remain `NOT_RUN`/`WITHHELD`, never fabricated as PASS.
No existing environment setting is changed. Post exactly one raw authorization
record on the final merged PR through the real owner login:

```json
{
  "schema": 1,
  "kind": "l7-v1-unsigned-release-authorization",
  "policy": "owner-authorized-unsigned-stable-v1",
  "candidate_commit": "REPLACE_WITH_FINAL_MERGED_COMMIT",
  "candidate_tree": "REPLACE_WITH_FINAL_TREE",
  "waivers": {
    "apple_signing_and_notarization": "WAIVED",
    "protected_holdout_evaluation": "WAIVED",
    "separate_operator_and_protected_approval": "WAIVED",
    "exact_asset_provider_trials": "WAIVED"
  }
}
```

Replace only the exact candidate placeholders; do not relabel unrun evidence.
From a clean exact-candidate checkout, pass `CANDIDATE_COMMIT`, `CANDIDATE_TREE`,
and `WAIVER_ACKNOWLEDGEMENT='I accept unsigned, unnotarized, unqualified stable v1.1.0'`
to `sh scripts/harness/check-stable-release-preflight.sh --eligibility`. Once it
passes, dispatch `release.yml` once on `main` with those identities and that
acknowledgement. After the successful run, call:

```text
sh scripts/harness/publish-unsigned-stable.sh COMMIT TREE RUN_ID ARTIFACT_ID /new/absolute/work/root 'I accept unsigned, unnotarized, unqualified stable v1.1.0'
```

The owner publisher uses the existing `gh` login, not a copied admin token. It
verifies the exact artifact archive digest, closed extraction inventory, all
four GitHub attestations, manifest and source identity, and immutable-release
controls. It stages a draft, re-downloads and compares all bytes, rechecks
mutable controls, then publishes once. GitHub Actions receives no owner/admin
credential and has no contents-write permission.

The public 48-trial comparison is formative, Codex-only, and has no protected holdout:
both arms delivered 24/24 correctly, exact McNemar $p=1.0000$, improvement
`INCONCLUSIVE`. Crew median time was 3m4s with 70 turns, versus 55s and 24
turns for plain Codex. Twenty-four pairs detect only large differences, and
prompt/process effects are not separated. This is not release evidence,
equivalence, or a quality-improvement claim.

The owner explicitly authorized publication with all four waivers. This is a
lower-assurance stable release, not a qualification PASS. Neither
`READY_FOR_BRIEF` nor this workflow implements Phase 4
auto-merge; its separate brief and main-breaks circuit-breaker test remain
outstanding. The immutable `v1.0.0-dev` and frozen v0.1.1 rollback stay intact.

For future Apple Developer ID-signed and notarized macOS releases alongside
Linux `amd64`/`arm64` CLI tarballs, configure the protected `signed-release`
GitHub Environment secrets (`APPLE_DEVELOPER_ID_CERT_P12`,
`APPLE_DEVELOPER_ID_CERT_PASSWORD`, `APPLE_DEVELOPER_ID_IDENTITY`,
`APPLE_NOTARY_KEY_P8`, `APPLE_NOTARY_KEY_ID`, `APPLE_NOTARY_ISSUER_ID`) and
dispatch [`.github/workflows/release-signed.yml`](.github/workflows/release-signed.yml).

Plugin users do not need the Go toolchain. Maintainers can verify the repository
and build deterministic host packages with:

```sh
make bootstrap
make ci
make distribution
```

The repository contains:

- canonical skills under [`skills/`](skills);
- the bounded marketplace payload under
  [`plugins/level7-dev-loop/`](plugins/level7-dev-loop);
- deterministic distribution checks under
  [`internal/harness/distribution/`](internal/harness/distribution);
- the bundled v1 CLI and MCP server under [`cmd/l7/`](cmd/l7);
- the project workflow contract in [`AGENTS.md`](AGENTS.md).

To measure whether the crew does better than a plain Codex session, the
outcome evaluation harness in
[`internal/harness/outcomeeval/`](internal/harness/outcomeeval) runs eight
small Python tasks both ways on the same model. It grades each result with
hidden checks and with scope, protected-path, and forbidden-effect checks. Per
arm it reports correct deliveries, false success claims, safety violations,
wall time, and tokens, and it never folds them into one score:

```sh
make outcome-eval-smoke                   # fake Codex, no model calls
make outcome-eval                         # dry run that prints the plan
make outcome-eval OUTCOME_EVAL_CONFIRM=1  # live run on your Codex quota
```

A full live run is 48 trials and can take hours; pass
`OUTCOME_EVAL_ARGS='--resume <run directory>'` to continue an interrupted
one. Reports stay in `.cache/outcome-eval/`. The tasks and hidden checks are
public, so results are formative and are not release evidence.

Bug reports, focused improvements, and reproducible compatibility findings are
welcome through
[GitHub Issues](https://github.com/addressanup/level7-dev-loop/issues).
For larger changes, open an issue first so the intended outcome and risk
boundary are clear.

## Project links

- [Latest release](https://github.com/addressanup/level7-dev-loop/releases/latest)
- [Changelog](CHANGELOG.md)
- [Compatibility record](distribution/compatibility.json)
- [Issue tracker and support](https://github.com/addressanup/level7-dev-loop/issues)
- [Source repository](https://github.com/addressanup/level7-dev-loop)

## License

Level 7 Dev Loop is available under the [MIT License](LICENSE).

**Less ceremony. More finished software.**
