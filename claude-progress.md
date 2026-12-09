# Progress Log

Read the Current Verified State at the start of every session; update it and
add a session entry before you stop. Only the last 5 sessions stay here
(`check_harness.py` enforces it); older ones move to `docs/progress/YYYY-MM.md`.
(The filename is a harness convention; any agent uses it.)

## Current Verified State

- Repository root: repository checkout root (contains `AGENTS.md`)
- Standard startup path: `./init.sh` (needs mise; installs the toolchain pinned in `mise.toml`)
- Product name: Gumption (binary `gumption`, module `github.com/snopoke/gumption`, repo `snopoke/gumption`, renamed by the owner 2026-11-26).
- Standard verification path: `./scripts/verify.sh` → `mise exec -- just check` (harness, gen-check, gofmt, go build, vet, lint (incl. lint_constraints), lint-canaries, arch, arch-canaries, test)
- Features passing: 10 / 58 (m0-001, m0-002, m0-013, m0-003, m0-014, m0-004, m0-015, m0-005, m0-006, m0-007 merged in PRs #13, #20, #21, #23, #24, #25, #26, #27, #28, #30).
- Web: `just check` now also runs `just web-deps` (npm ci when the lockfile changed) and `just web-check` (tsc, ESLint + dependency-cruiser, web lint canaries, Vitest, vite build). `just e2e` (Playwright smoke against the real binary) is not in `just check` until CI installs a browser (m0-009).
- PR #29 (`claude/m0-006-1796789915`): on the owner's instruction, main was merged in with every conflict resolved to main's m0-006, and the duplicate implementation was dropped. It now carries only a gen-check addition: a Go file outside the generated directories that claims the generated header fails `just gen-check` (closes the Session 006 risk). Agent-owned paths only.
- Open human decisions: none.
- Current blocker: none.

## Session Log

### Session 011

- Date: 2026-12-08
- Goal: m0-015 "Arch check for packages whose files are all behind build constraints".
- Completed (PR #26, branch `sk/funny-bohr-pzype5`):
  - `scripts/arch.py`, run by `just arch`. The host run works on a temporary copy where each directory that loads no file for the host gets an empty stub (`zz_arch_deepscan_stub.go`). When no directory needs a stub, go-arch-lint runs on the project in place, so today's tree behaves as before. The script then runs go-arch-lint once more for each configuration that the non-test files behind constraints need. It picks configurations with `lint_constraints.build_plan`, and passes tags through `GOFLAGS`. Each extra run uses its own stubbed copy. A file that no configuration loads fails by name.
  - `scripts/arch_canaries.py`: 6 build-constraint cases through `scripts/arch.py`, plus a control showing that plain go-arch-lint still aborts. The cases are: tag-only, GOOS-only, prod plus !prod, a forbidden import, a forbidden injection that only deep scan sees under `-tags prod`, and an unloadable file. Each case also checks that the output names project paths, not the temporary copy. `scripts/test_arch.py`: 6 unit tests.
- Agent decisions:
  - No `.go-arch-lint.yml` change. A per-component `deepScan: false` would need an entry for every such package and would weaken the check. A stub plus extra runs keeps deep scan on for every file.
  - Test files are not planned: deep scan never loads tests (go/packages `Tests` is off). Their imports are checked by the host run.
  - Directories that hold only the ruleguard rules files (`tools/ruleguard`, deep scan off) are not stubbed. This keeps the in-place run for today's tree.
  - The `human_gate` says the owner approves, so the PR is left for the owner even though it touches only agent-owned paths (same as m0-014).
- Verification run: see m0-015 `evidence`. Mutation check: dropping the extra runs, the stubs, stubbing under extra configurations, GOOS, the unloadable failure, or the path rewrite each fails `just arch-canaries`.
- Review: round 1 **Block**. The handoff was not updated, and stubbing under an extra configuration had no canary (the prod plus !prod case now covers it). Optional findings taken: a path-rewrite assertion, a stricter GOOS canary, and the nested-module and node_modules limits documented. Round 2 **Revise**: the stricter GOOS canary rejected trees with other stubbed packages, so step 1 failed (`just check` exit 1). Fixed: the regex now only excludes the canary package from the windows stub list, and every case runs with an unrelated tag-only package present. Round 3: **Accept** (all 2s).
- Known risk or unresolved issue:
  - An extra-configuration run deep-scans every package that loads in that configuration. A package that does not type-check there (other than one with no file, which is stubbed) fails the run.
  - A nested module that holds only tagged files fails with go-arch-lint's raw error, not a named line.
- Next best step: owner merges PR #26, then the next ready feature in `feature_list.json`.

### Session 012

- Date: 2026-12-08
- Goal: m0-005 "Run merge rules with property-based tests".
- Completed (PR #27, branch `sk/dreamy-knuth-w9f6m8`):
  - `internal/domain/run.go`: `Run`, `RunKey`, `RunState` (`stale` and `lost` derived), `RunStateOf`, `RunFromEvent`, `Merge`, `MergeEvents`. `run_compare.go`: total orders used to break ties.
  - `run_property_test.go` (testing/quick, seed 20261208, 2000 cases each): commutativity, associativity, idempotence, zero-run identity, order and duplicate independence, parts equal the whole, and an oracle for every field. `run_test.go`: scenarios, derived states, key mismatch, a reused event ID differing in any one field.
  - `docs/concepts/runs-and-merge-rules.md` (new), `internal/domain/AGENTS.md`, `port.go`, `docs/protocol/event-v1.md`.
- Agent decisions (all in the concept page):
  - Lifecycle ranks: enqueued 1, started and heartbeat 2, the five terminal types 3. Terminal types share one rank, so the later terminal event wins (design: "ties broken by timestamp"); then the greater event ID.
  - A heartbeat sets state `started` but not `started_at`; it sets `last_heartbeat_at` (needed for stale detection).
  - `duration_ms` and `error` come from the event that set the state. `task_name`, `queue`, `env` and `tags` come from the earliest event that carries them, `worker_id` from the latest.
  - Tags come from one event, not a union of all events' tags. This keeps the 32-key limit and a simple ClickHouse `argMin`. It replaces the earlier protocol-doc wording "the per-run limit across a run's events is applied when events merge". Consequence: tags a worker adds after enqueue are dropped if the enqueue event had tags. Revisit if the pilot needs worker-added tags (a per-key union with a cap is also a valid merge).
  - Times are normalised to UTC and event IDs lower-cased, so the same instant or ID in another spelling merges as one.
  - Every field is a min or max over a total order: values that tie on (ts, event_id) are ordered by value, so a reused event ID with different content is still deterministic. An event ID reused with a different ts counts as two events.
  - Property tests use stdlib `testing/quick` with math/rand (domain may import no third-party module, tests included); two `//nolint:gosec` for G404 with reasons.
- Verification run: see m0-005 `evidence`. Mutation check: about 30 mutations of `run.go`/`run_compare.go` (rules, directions, tie-breaks, UTC, case, normalisation), each caught by a failing test once round-1 fixes were in.
- Review: round 1 **Revise**. Three error tie-breaks (Message, Lineno, InApp) survived mutation; `sameKeyRuns` picked a key in map order; AGENTS.md wrongly said a union breaks idempotence; the tag-rule change was not recorded. All fixed: `TestMergeOrdersReusedIDsByContent` flips one field at a time (also caught the tags tie-breaks), `sameKeyRuns` checks every shared key in sorted order.
  Round 2: **Accept** (all 2s); 36 reviewer mutations, all caught except three that only reverse which value wins a tie. Its optional nit is fixed: `TestMergeTieGoesToGreaterValue` pins the direction (catches those three).
- Lesson for agents: a mutation harness must report build failures; grepping only `--- FAIL` makes a non-compiling mutant look like a survivor.
- Known risk or unresolved issue: the eventstore (ClickHouse `task_runs`) must implement the same tie-breaks; `argMax` by a tuple ending in event_id is not enough for a reused event ID with different content. Its feature should test agreement with `domain.MergeEvents`.
- Next best step: PR #27 merged by the builder (if not, merge it: agent-owned, Accept recorded). Then the next ready feature in `feature_list.json`.

### Session 013

- Date: 2026-12-09
- Goal: apply the owner's D-011 answer; m0-006 "OpenAPI skeleton with generated server and drift check".
- D-011 answered "C" by the owner on #22: every module may import the `platform` port, every module but `platform` the `domain` port. Applied: each "May import" cell of `docs/design.md` names them (and a sentence above the table), `.go-arch-lint.yml` lists them, `scripts/arch_canaries.py` reads named modules in the `api` cell (3 new tests), ADR 0002 and the module `AGENTS.md` files updated. Canary now predicts 1841 forbidden imports (was 1901).
- Completed (branch `claude/m0-006-1796775594`):
  - `api/openapi.yaml` (3.1): `GET /healthz`, `GET /readyz`; `Problem` (RFC 9457), `ReadinessProblem` (allOf), `PageInfo`, `Timestamp`, `DurationMs`; parameters `Project`, `Cursor`, `Limit`; security schemes `sessionCookie` and `bearerToken`, required by default.
  - `just gen`: oapi-codegen v2.9.0 (strict server, std-http-server), pinned with a `tool` directive in `go.mod`; output `internal/api/gen/server.gen.go`.
  - `just gen-check` (in `just check`): `scripts/gen_check.py` copies the working tree to a temp dir, runs `just gen` there and compares the generated directories both ways (stale, missing, extra). Tests: `scripts/test_gen_check.py`.
  - `internal/api/server`: `New(Options)` implements the strict interface; `/readyz` runs `api.ReadinessCheck`s (port, `internal/api/port.go`) with a per-check timeout; every error the server writes (404, 405, decode 400, handler 500) is problem+json.
  - `internal/api/contract_test.go`: valid 3.1, x-permission on every operation, `/api/v1`/`/ingest/v1` prefixes, problem+json error responses, shared components, authenticated by default. `internal/api/server` tests validate real responses against the spec with kin-openapi's `openapi3filter`.
  - `gumption serve [--listen ADDR]` (default `:8080`), `docs/api/conventions.md`, README, `internal/api/AGENTS.md`.
- Agent decisions:
  - Probes stay at the root (`/healthz`, `/readyz`), outside `/api/v1`; every other path must be versioned.
  - `x-permission` grammar: `public` or `<resource>:<action>`. `public` if and only if `security: []`; the action list comes with identity (M1).
  - The drift check regenerates on a copy instead of `git diff` after regenerating in place, so it never clobbers uncommitted work and also catches extra files.
  - No graceful shutdown in `serve`: it needs a goroutine, and naked `go` is only allowed in `internal/platform`, which has no supervisor yet. Add one with the first long-running worker.
  - Readiness failures return `application/problem+json` with a `checks` extension member, so the error convention has no exception.
- Canaries: a hand edit of `internal/api/gen/server.gen.go` fails `just check` (gen-check: "stale"); a spec edit without `just gen` fails gen-check; removing `x-permission` from `/readyz` fails `TestEveryOperationDeclaresPermission`; a wrong healthz body fails the contract validation. All reverted.
- Verification run: see m0-006 `evidence`. `just check` exit 0; clean-clone `./init.sh` exit 0; CI `verify` green.
- Review: round 1 **Revise** (19/19 reviewer mutations caught; `TestDefaultCheckTimeout` used a wall-clock window; `internal/identity/AGENTS.md` missing from the human-owned list). Fixed: monotonic bounds `[start+T, end+T]`. Round 2: **Accept** (all 2s).
- Known risk or unresolved issue: `serve` has no graceful shutdown; kin-openapi's 3.1 support is partial.
- Next best step: the owner reviews and merges PR #28, then close #22. Next ready feature: m0-008 (m0-007 needs #28 merged).

### Session 014

- Date: 2026-12-09
- Goal: m0-007 "Web app skeleton on the generated API client". Startup: PR #28 had merged and D-011's issue #22 was already closed; no open decisions.
- Completed (branch `claude/m0-007-1796804411`):
  - `web/`: Vite 8, React 19.3, TypeScript 5.9 (strict, `noUncheckedIndexedAccess`, `exactOptionalPropertyTypes`), TanStack Router (code-based routes) + Query, Tailwind v4, shadcn/ui (Button, Badge, Card) in `src/components/ui/`. Features: `health` (server status badge polling `/healthz`), `overview` (empty-state landing page), `not-found`; composed in `src/app/router.tsx`.
  - Client: `just gen` also runs openapi-typescript into `web/src/api/gen/schema.gen.ts`; `src/api/` wraps openapi-fetch (`createApiClient`, `ApiProvider`, `useApi`). `scripts/gen_check.py` covers `web/src/api/gen` and links `web/node_modules` into its copy (2 new tests).
  - Guardrails: `web/eslint.config.js` (typescript-eslint strictTypeChecked, explicit `no-explicit-any` and `no-non-null-assertion`, network globals banned outside `src/api`, `noInlineConfig`); `web/.dependency-cruiser.cjs` (no cross-feature imports, HTTP clients and `src/api/gen` only in `src/api`, shared code feature-free, no cycles, no devDependencies in app code); `web/scripts/lint-canaries.mjs` (19 cases plus a control).
  - Go: package `web` (`web/embed.go`) embeds `web/dist` and serves it (hashed assets immutable, content ETags, SPA fallback for extension-less paths, 404 for missing files, 503 when the binary was built without the SPA, CSP and other security headers). `gumption serve` routes `/api/`, `/ingest/`, `/healthz`, `/readyz` to the API and everything else to the UI (`routes`, `TestRoutesSplitAPIFromUI`).
  - Smoke: `web/e2e/smoke.spec.ts` via `just e2e` (6 tests, light and dark, fails on any console error, CSP included); screenshots in `docs/evidence/m0-007/`.
  - Recipes: `web-deps` (stamped npm ci), `web-check`, `web-typecheck`, `web-lint`, `web-lint-canaries`, `web-test`, `web-build`, `e2e`. `init.sh` uses `just web-deps`.
- Agent decisions:
  - `web/dist/.gitkeep` is committed (`.gitignore` keeps only it) so `go build` works from a clean checkout; a Vite plugin restores it after each build.
  - npm packages can ship Go files (flatted does), which broke `go list ./...` and go-arch-lint. `go.mod` gets `ignore ./web/node_modules`; `scripts/arch.py` checks a copy without `node_modules` when one holds Go files. A component for `web/node_modules/**` was tried and rejected: go-arch-lint fails when a component's directory is missing (a clean checkout). `ignore` does not stop imports, so an arch canary proves that a project file importing npm Go code still fails `just arch`.
  - `.go-arch-lint.yml` gets component `web` (root package only, stdlib only; only `cmd` may import it); the arch canary matrix covers it (1975 forbidden imports, was 1841).
  - TypeScript 5.9, not 6/7: typescript-eslint supports `<6.1` and openapi-typescript `^5`. ESLint 10.16 (10.0 pulled a vulnerable minimatch; `npm audit` clean).
  - "Calling fetch directly" is enforced by ESLint (globals and `window.`/`globalThis.`/`self.` properties), since dependency-cruiser sees imports, not calls; dependency-cruiser bans HTTP client packages outside `src/api`.
  - `.github/CODEOWNERS` adds `web/eslint.config.*` and `web/tsconfig*.json`: `docs/harness/ownership.md` already lists lint configs as human-owned.
  - The Playwright smoke test is `just e2e`, not part of `just check`: CI has no browser yet, and adding one is a CI change (m0-009).
- Verification run: see m0-007 `evidence`. `just check` exit 0 (66 s); clean-clone `./init.sh` exit 0 with a clean tree after; `go build ./...` and `go test ./web/ ./cmd/gumption/` pass in a clean clone with no `node_modules` and no SPA build.
- Canaries run and reverted: a hand edit of `schema.gen.ts` (stale), a spec summary change without `just gen` (both generated files stale), a deleted `schema.gen.ts` (missing); turning off `no-non-null-assertion` and weakening `no-cross-feature` each fail `web-lint-canaries`.
- Known risk or unresolved issue: the Playwright smoke test runs only where Chromium is installed, until m0-009 adds it to CI. The JS bundle is one 376 kB chunk (120 kB gzip); route-level code splitting comes with the first heavy screen.
- Review: round 1 **Revise** (Verification 1: the two dark screenshots predated the `dark:invert` logo fix; Maintainability 1: no canary guarded the tsconfig strictness flags although `web/AGENTS.md` said so; Handoff 1: "run `just e2e` in CI" was not on m0-009). Fixed: screenshots re-taken; 4 `tsc` canaries (removing `noUncheckedIndexedAccess` or `exactOptionalPropertyTypes` fails one; removing `strict` fails the control); m0-009 and m0-012 notes. Optional ones taken: full CSP asserted, `navigator.sendBeacon` banned, alias limit documented, inline-disable canary renamed.
- Review round 2: **Accept** (all 2s) on 1ab0325; the reviewer re-ran the mutations (each flag, sendBeacon, CSP) and matched all four screenshots byte for byte. Its wrap nit in `web/AGENTS.md` fixed.
- Next best step: the owner reviews and merges PR #30. Next ready feature: m0-008. m0-009 (CI) needs #30 merged and must add `just e2e` to CI (its notes).

### Session 015

- Date: 2026-12-09
- Goal: the owner asked to resolve PR #29's conflicts. #29 was a second m0-006 (and D-011) built in parallel with #28, which had merged, and m0-007 (#30) had merged on top.
- Completed (branch `claude/m0-006-1796789915`, PR #29):
  - The owner chose "take main, port extras". Main was merged in and all 24 conflicts were resolved to main's version. The duplicate `internal/api/httpapi` and `internal/api/gen/oapi-codegen.yaml` were removed, as were four auto-merged hunks that were redundant with main or would break it. After the merge commit the tree was identical to `origin/main`.
  - Ported the one gap main lacked: `scripts/gen_check.py` reports `claims:` for a Go file outside `GENERATED_DIRS` whose header (as `check_nolint.is_generated` reads it) says it is generated. golangci-lint skips such files. This was the Session 006 risk. 4 new tests in `scripts/test_gen_check.py`.
  - Not ported, because main already covers them: #29's contract-test cases (main validates the spec with kin-openapi and checks permissions, the prefix, problem responses and default security) and `nosniff` (main's `internal/api/server/problem.go`).
- Verification run: `./init.sh` exit 0 on the merged tree. Canary: a hand-written `cmd/gumption/sneaky.go` with the header made `just gen-check` fail with `claims: cmd/gumption/sneaky.go ...`; removed.
- Lesson for agents: two builder sessions took the same feature (m0-006) at the same time. Before starting, check open PRs and branches for the feature as well as `feature_list.json` on `main`; an `owner` set only on an unmerged branch is invisible to a session started from `main`.
- Review round 3 (73df3c2) was **Revise**: a header after a leading `/* ... */` escaped, because `check_nolint.is_generated` stops at block comments while `go/ast.IsGenerated` and golangci-lint do not. The owner merged #29 at 73df3c2 before the fix was pushed, so the fix went in a follow-up PR: gen_check's own looser `claims_generated` (any "Code generated ... DO NOT EDIT" line before `package` counts), and tests for block comments, CRLF, same-prefix directories and non-Go files.
- Next best step: m0-008 (PR #31 open from another session) or the next ready feature not already in an open PR.
