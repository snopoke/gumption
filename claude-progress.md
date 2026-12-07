# Progress Log

Read the Current Verified State at the start of every session; update it and
add a session entry before you stop. Only the last 5 sessions stay here
(`check_harness.py` enforces it); older ones move to `docs/progress/YYYY-MM.md`.
(The filename is a harness convention; any agent uses it.)

## Current Verified State

- Repository root: repository checkout root (contains `AGENTS.md`)
- Standard startup path: `./init.sh` (needs mise; installs the toolchain pinned in `mise.toml`)
- Product name: Gumption (binary `gumption`, module `github.com/snopoke/gumption`, repo `snopoke/gumption`, renamed by the owner 2026-11-26).
- Standard verification path: `./scripts/verify.sh` → `mise exec -- just check` (harness, gofmt, go build, vet, lint, lint-canaries, test)
- Features passing: 3 / 57 (m0-001, m0-002, m0-013).
- m0-001, m0-002: `passing` (PRs #13 and #20 merged by the owner). `just check` includes lint and lint canaries.
- m0-013: `passing` on PR #21 (`sk/youthful-gates-hqotha`), reviewer Accept; it touches `.golangci.yml`, so it is ready and waits for the owner to merge.
- Open human decisions: none. D-001 and D-003 to D-010 decided (PR #12, merged). D-002 decided by the owner in session: rename to **Gumption** (rename PR on `chore/rename-gumption`, closes #2).
- Current blocker: none. Next ready feature: m0-003 "Module skeletons with ports and enforced import rules"; m0-014 (lint files behind build tags) waits on m0-013.

## Session Log

### Session 003

- Date: 2026-11-26
- Goal: apply the owner's decision answers, then implement m0-001.
- Completed:
  - All ten `needs-human` issues had answers from `snopoke`. D-001 and D-003 to D-010 are recorded as decided and applied on `chore/apply-decisions-d001-d010`, PR #12 (merged by the owner; closed #1 and #3 to #10). That PR adds `LICENSE` (Apache-2.0), new feature m4-010 (lite PostgreSQL/TimescaleDB EventStore, required by m4-009), gate text for D-006/D-007/D-008, and resolved open questions in `docs/design.md`.
  - D-002: the owner asked for a collision check. It was posted on issue #2 (risk medium-high; recommends renaming, with "taskscope" as the top candidate). The entry stays open.
  - m0-001 on `feat/m0-001-toolchain`, PR #13: `go.mod`, `cmd/gumption` (`version` and `help`, tested), `mise.toml`, `justfile` (`just check`), and `init.sh`/`verify.sh`/CI now run on the pinned toolchain.
- Supporting fix: `scripts/test_check_harness.py` had three canaries that assumed `features[0]` had no owner, no evidence and was not passing. They failed as soon as m0-001 went `in_progress`. Each now sets its own precondition and asserts the same rule.
- Agent decisions:
  - Module path is `github.com/snopoke/gumption`, matching the decided name. The repo URL differs until the owner renames the repo; that only matters for external `go get`.
  - Pinned versions are the latest stable releases per `mise latest`, except Python 3.13. Python 3.13 is the top of the D-007 matrix; 3.15 is too new for the SDK.
  - `init.sh` start command is `version` until a `serve` command exists.
  - `just check` also runs a gofmt check.
- Verification run: on a fresh clone, `mise install`, `go run ./cmd/gumption version`, `just check` and `./init.sh` all exit 0. Canaries (gofmt, failing test, vet, harness) each made `just check` fail. CI `verify` is green on PR #13. Details are in the m0-001 `evidence`.
- Commits (PR #13, rebuilt): `chore(features): start m0-001`, `feat(tooling): Go module, gumption binary, mise toolchain and just check`, `chore(decisions): link D-002 collision report`, `docs(progress): m0-001 evidence, session 003 log and handoff`. Also the decisions commit (PR #12) and `chore: rename the project to Gumption (D-002)` on `chore/rename-gumption`.
- Review: reviewer agent returned Revise. The main finding was that `go build ./...` had written a 2.4 MB `conveyor` binary that `git add -A` committed. Removed. The owner then authorized a force-push, so the branch was rebuilt from `main` and the binary is in no commit. Also fixed: building with `-o /dev/null`, and gitignoring `/conveyor`. Also fixed: exact Python pin, robust gofmt recipes, init.sh `mise env` failure handling, `just run` quoting, empty-stdout assertions. Lesson for agents: check `git status` before `git add -A`. Re-review: **Accept** (single 1 in Handoff, fixed).
- Known risk or unresolved issue:
  - The owner merged PR #12 before the D-002 report-link commit reached it; that commit was carried into PR #13 (cherry-pick) after merging `main`.
  - D-009 = C means sessions start only when the owner starts them.
- Next best step:
  - If PR #13 is merged or approved, set m0-001 to `passing` and start m0-002.
  - If the owner requests changes, address them on `feat/m0-001-toolchain`.
- Late in the session the owner (in chat) answered D-002: rename to Gumption, and asked for the force-push.
  - Recorded D-002 as decided.
  - Renamed docs, harness and backlog on `chore/rename-gumption`. Excluded: GitHub URLs (`snopoke/conveyor`), decision history, the progress log, and the files PR #13 owns.
  - Rebuilt PR #13 with `cmd/gumption` and module `github.com/snopoke/gumption`, then re-verified on a fresh clone.
- The owner renamed the GitHub repository to `snopoke/gumption`. All links in `DECISIONS.md`, `feature_list.json` and the handoff were updated; older session entries above keep the old URLs, which GitHub redirects.

### Session 004

- Date: 2026-11-26
- Goal: Owner asked why they were merging every PR. Make the harness say who merges.
- Completed: `AGENTS.md` → Pull requests now says the builder merges PRs that touch only agent-owned paths (green CI + reviewer Accept recorded in the PR), the human merges PRs that touch CODEOWNERS paths, and bookkeeping travels in the feature PR instead of a PR of its own. Same rule mirrored in `docs/harness/README.md` (roles, loop), `docs/harness/ownership.md` (Who merges), `docs/harness/clean-state-checklist.md`, and the PR template.
- Why: PRs #11 to #14 touched human-owned paths, so the owner's merge was by design. PRs #15 and #16 touched only bookkeeping files and still waited for the owner, because no rule told the builder to merge and bookkeeping had its own PRs.
- Verification run: `./init.sh` (`harness: ok`, 15 harness tests, go build/vet/test).
- Commits: `docs(harness): say who merges each PR` on `sk/elegant-cori-xxavz8`.
- Known risk or unresolved issue: agents act through the owner's GitHub account, so they cannot approve a PR. If branch protection on `main` requires an approving review on every PR, the builder's merge of an agent-owned PR will be refused; the rule then says to leave the PR ready and note it in the handoff. Only the owner can check or change that setting. This PR itself touches human-owned paths, so the owner merges it.
- Next best step: m0-002.

### Session 005 (harness)

- Date: 2026-11-26
- Goal: keep the files every session reads from growing with the project (owner request).
- Completed: `DECISIONS.md` keeps open entries in full and decided ones as one line each; the full decided text moved to `docs/decisions/archive.md`. `claude-progress.md` keeps the last 5 sessions; older ones go to `docs/progress/YYYY-MM.md`. Evidence items are capped at 400 characters and 15 per feature. Fully passing milestones move to `docs/features/<milestone>.json`, which `check_harness.py` and `session-brief.sh` also read. `AGENTS.md` end-of-session steps, the clean-state checklist and `docs/harness/README.md` describe the new rules.
- Verification run: `python3 scripts/check_harness.py` and its unit tests (25, including 12 new canaries). `mise` was not available in this container, so `just check` runs in CI only; no Go code changed.
- Commits: `chore(harness): cap the size of files read at session start`.
- Known risk or unresolved issue: none. PR #17 merged first; its D-002 update was carried into `docs/decisions/archive.md` and the one-line D-002 and D-008 entries when merging main.
- Next best step: m0-002.

### Session 006

- Date: 2026-12-07
- Goal: m0-002 "Strict Go lint with size limits".
- Completed (PR #20, branch `feat/m0-002-strict-lint`):
  - `.golangci.yml`: standard linters plus gosec, exhaustive, funlen 80, revive `file-length-limit` 500, gocritic with ruleguard, nolintlint and a set of bug-finders. No issue caps; `uniq-by-line: false`.
  - `tools/ruleguard/rules.go`: two custom rules, no `go` statements outside `internal/platform`, and the 80-line limit for function literals (funlen only measures declarations).
  - `just check` now runs `lint` and `lint-canaries`. `scripts/lint_canaries.py` runs the real config on a throwaway module (22 cases, with controls at each limit). `scripts/check_nolint.py` rejects suppression of the size and goroutine rules.
- Supporting fix: `cmd/gumption/main.go` ignored write errors (errcheck). `run` now writes through `dispatch` and exits 1 when stdout or stderr fails; `TestRunReportsWriteFailure` covers it.
- Agent decisions:
  - funlen counts the lines after the `func` line up to the closing brace, so "80 lines" is the body. The feature says "funlen 80", so that is the setting.
  - Tests may start goroutines (path exclusion for `_test.go`); everything else outside `internal/platform` may not.
  - The goroutine rule needs `github.com/quasilyte/go-ruleguard/dsl` in `go.mod`. It is the module's first dependency, used by lint only and not linked into the binary (build tag `ruleguard`). It will appear in module lists (SBOM, govulncheck).
  - `/tools/ruleguard/` was added to `.github/CODEOWNERS`, so the custom rules are owned like the lint config.
  - `just lint` keys golangci-lint's cache on the config and rules, because that cache does not notice a change to the ruleguard file. It also fails on any golangci-lint warning.
  - `check_nolint.py` accepts one spelling, `//nolint:name[,name] // reason`, and rejects every other nolint-like comment. Mirroring golangci-lint's loose parsing failed four reviews in a row.
- Verification run: all three m0-002 steps; see its `evidence`. `./init.sh` exit 0. CI `verify` green on b5193ef.
- Review: six rounds, each by a separate reviewer agent. Rounds 1 to 5 were Revise (function literals not covered; a false comment; evadable suppression check, four times; stale lint cache). Round 6: **Accept**, with a single 1 in Maintainability, followed up as m0-013.
- Lessons for agents:
  - golangci-lint shows one finding per line by default, which hid funlen behind `unused` in the first canary. The config turns that off.
  - Do not use `git checkout <file>` to undo a temporary mutation of a file that has uncommitted edits; it reverted real edits once this session (caught and redone).
  - A manual canary file in a new directory under `internal/` fails the harness step before lint runs. Put canaries in `cmd/gumption/`.
- Known risk or unresolved issue:
  - Linter-specific comments (`#nosec`, `//exhaustive:ignore`, `//lint:ignore`) still silence their findings, and a `.golangci.json` would shadow `.golangci.yml`. Both are m0-013.
  - A file with a real `Code generated ... DO NOT EDIT.` header before `package` is not linted. The regenerate-and-diff feature (guardrail 3) must include a canary for a hand-written file that claims the header.
  - Files excluded by build constraints on Linux are not linted by `./...`.
- Next best step: the owner merges PR #20. Then m0-013, then m0-003.

### Session 007

- Date: 2026-12-07
- Goal: m0-013 "Close remaining lint suppression routes".
- Completed (PR #21, branch `sk/youthful-gates-hqotha`):
  - `scripts/check_nolint.py` rejects the linters' own suppression comments: `#nosec`, `//gosec:`, `//exhaustive:`, `//lint:`, `//revive:`, `@contextcheck(`, `//nozero` and `//bodyclose:`, matched loosely. It also rejects a `//nolint` whose text mentions contextcheck without listing it, and "Code generated"/"DO NOT EDIT" in hand-written files. It reads files with `newline=""`.
  - `.golangci.yml`: gosec `nosec: true`. `just lint` and `scripts/lint_canaries.py` pass `--config .golangci.yml`; the canary module carries a decoy `.golangci.json`.
  - Five new canaries (27 cases): `go work(1)`, gosec `#nosec` and `//gosec:disable`, a loose generated header (catches `lax`), and a standard-header control (catches `disable`).
- Findings, verified against the linters' source and by running them:
  - nilerr honours `//lint:ignore nilerr`; golangci-lint does not apply staticcheck's own `//lint:` directives.
  - contextcheck skips a whole function whose doc comment starts `//nolint:` and contains "contextcheck" anywhere (`docFlag` in kkHAIKE/contextcheck v1.1.6), so `//nolint:unparam // contextcheck noise` silenced it. It also honours `// @contextcheck(req_has_ctx)`.
  - makezero skips a line with a comment starting `nozero`; bodyclose exempts callers of a function whose doc comment is `//bodyclose:handled`; unparam (mvdan.cc/unparam `generatedDoc`) skips a file whose first comment contains "Code generated" or "DO NOT EDIT" anywhere. Each confirmed with a temporary file.
  - exhaustive reads only exact `//exhaustive:` directives (`ast.ParseDirective`); gosec with `nosec: true` ignores both of its comment forms.
  - Without `--config`, a version-only `.golangci.json` replaced `.golangci.yml` (0 issues on an 81-line function).
- Agent decisions:
  - Reject the linters' own comments in the script even where config also disables them (gosec), so one rule covers all of them.
  - The script errs towards rejecting: the same text in a string literal or prose fails too (README says so).
  - New backlog item m0-014: files behind build tags or other platforms are not linted by `./...`.
- Verification run: all six m0-013 steps; see its `evidence`. `just check` exit 0. CI `verify` green on 6a0a017.
- Review: round 1 Revise (the contextcheck annotation; docs said staticcheck honours `//lint:`; evidence and handoff missing). Round 2 Revise (makezero `nozero`, bodyclose `//bodyclose:handled`; the builder then found unparam's loose generated check). Round 3 Revise (`nozero` on a later line of a block comment; revive also skips files with a generated line anywhere). Round 4 Revise (`nozeroé`: Go's `\b` is ASCII-only). Round 5: **Accept** (all 2s); its optional nit (a carriage return inside a block-comment `nozero`) is fixed too.
- Lesson for agents: when a Python check mirrors a Go parser, compare character classes (`\b`, `\s`, case) and line handling with the Go source; the gaps in rounds 3 and 4 were all of that kind.
- Known risk or unresolved issue: other linters may gain directives of their own in a golangci-lint upgrade; the bump PR should grep the new versions for comment parsing (round 2 grepped every enabled linter in 2.15.0).
- Next best step: the owner merges PR #21. Then m0-003.
