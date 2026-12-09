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
- Databases (m0-008, merged in PR #31): `just db-up` (compose.yaml: PostgreSQL 18, ClickHouse 25.8 low-memory), `just migrate` (`gumption migrate`, goose behind a PostgreSQL advisory lock), sqlc in `just gen`, `just test-integration` (testcontainers; needs Docker, not in `just check` or CI until m0-009). In a cloud sandbox, start Docker with `dockerd &` first.
- Features passing: 12 / 58 (m0-001, m0-002, m0-013, m0-003, m0-014, m0-004, m0-015, m0-005, m0-006, m0-007, m0-008, m0-011 merged in PRs #13, #20, #21, #23, #24, #25, #26, #27, #28, #30, #31, #32).
- Web: `just check` now also runs `just web-deps` (npm ci when the lockfile changed) and `just web-check` (tsc, ESLint + dependency-cruiser, web lint canaries, Vitest, vite build). `just e2e` (Playwright smoke against the real binary) is not in `just check` until CI installs a browser (m0-009).
- `gumption sim` (m0-011, PR #32): synthetic protocol-v1 events to stdout, a file, or an ingest URL; package `cmd/gumption/sim`; docs in `docs/sim.md`.
- Open human decisions: none.
- Current blocker: none.

## Session Log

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
- #33 (that follow-up) was merged on the owner's request before its review came back. The verdict was **Block**: the new reader split lines with `str.splitlines()`, so a `package x` hidden after U+2028, `\x85`, `\f`, `\v`, `\x1c` or a lone `\r` inside a `//` comment ended its scan early, while Go read the whole line as one comment and still treated the file as generated. The old reader caught those cases, so this was a regression. Fixed in a further PR: gen-check now asks Go itself (`go/ast.IsGenerated` via `go run` of a stdlib-only helper), and a comment-aware Python reader that splits on `\n` only acts as a second opinion. Either one fails the check. Each bypass has a test that fails on the #33 code.
- Lesson for agents: when a Python check mirrors a Go rule, ask Go. `check_nolint.py:99-100` already warned about `splitlines()`.
- Next best step: m0-008 (Session 016).

### Session 016

- Date: 2026-12-09
- Goal: m0-008 "Dev dependencies, migrations framework, and integration test harness" (scheduled builder; no open PRs at start, so no overlap).
- Completed (PR #31, branch `sk/awesome-euler-8y3ob9`):
  - `compose.yaml` (PostgreSQL 18-alpine, ClickHouse 25.8, ports on 127.0.0.1, dev-only credentials) and `deploy/clickhouse/low-memory{,-users}.xml`.
  - `schema/postgres/00001_init.sql`, `schema/clickhouse/00001_init.sql` (no-op; goose creates `goose_db_version`); `schema/embed.go` (package `schema`, only `cmd` imports it: ADR 0003 proposed, `.go-arch-lint.yml` component, arch canaries extended).
  - `internal/metastore/postgres`: `Open`, `Migrate` (session advisory lock `MigrationLockKey` = first 8 bytes of sha256("gumption:migrate"), goose Provider, steps run under the lock), sqlc output `sqlcgen/`. `internal/eventstore/clickhouse`: `Open`, `Migrate`.
  - `gumption migrate` (cmd/gumption/migrate.go), `just db-up|db-down|migrate|test-integration`, sqlc pinned in `mise.toml`, `just gen`/`gen-check` cover sqlc.
  - Integration tests (tag `integration`): `pgtest`/`chtest` helpers read the image from `compose.yaml`; lock tests use a gate advisory lock so overlap is deterministic.
  - Docs: `docs/dev/databases.md`, module `AGENTS.md`, README, `docs/evidence/m0-008/verification.md`.
- Agent decisions:
  - pgx v5 (pool) for PostgreSQL; goose gets a `database/sql` wrapper (`stdlib.OpenDBFromPool`). sqlc emits pgx/v5 code.
  - One PostgreSQL lock covers both stores: ClickHouse has none, so `postgres.Migrate` takes steps and cmd passes the ClickHouse migrations as one.
  - Own lock instead of goose's `lock.NewPostgresSessionLocker`: the lock has to span the ClickHouse step too, and the tests need the key.
  - DSNs come from flags, then `$GUMPTION_POSTGRES_DSN`/`$GUMPTION_CLICKHOUSE_DSN`, then the compose defaults, resolved after parsing so `-h` never prints a password from the environment. The configuration file (m1-001) replaces the variables.
  - Migrations at `serve` startup are deferred to the first feature that gives `serve` a database.
  - The first sqlc query is `ServerVersionNum` (no tables exist yet).
  - The compose file sets no `nofile` ulimit (the sandbox cannot raise it; ClickHouse only warns).
- Verification run: see m0-008 `evidence` and `docs/evidence/m0-008/verification.md`. Mutations: a no-op lock fails 4 lock tests; editing sqlc output or a query without `just gen` fails `just gen-check`.
- Lesson for agents: the first concurrency test raced two goroutines and the control (no lock) passed only sometimes. Make overlap deterministic: hold a gate lock inside the migration and wait for `pg_stat_activity` to show the waiters. Give each migrator its own pool, or they starve each other.
- Known risk or unresolved issue: `just test-integration` needs Docker and is not in CI yet (m0-009). Integration-test containers take about 10 s per package.
- Review: round 1 **Accept** (all 2s, fresh subagent). Optional findings left as follow-ups in the m0-008 `notes`: no test asserts that cmd runs the ClickHouse step inside the lock; duplicated compose-image regex; the cancel test's deadline also covers `pool.Acquire`.
- Next best step: the owner merges PR #31 (human-owned paths). Then m0-009 (CI, which must run `just test-integration` and `just e2e`).

### Session 017

- Date: 2026-12-09
- Goal: m0-011, `gumption sim` synthetic workload generator (scheduled builder run). Session 016 (m0-008, PR #31) ran in parallel and merged first.
- Overlap guard: the only open PR, #31, is non-draft and touches CODEOWNERS paths, so it waits on the owner and does not block. m0-008 and m0-009 are therefore not ready on `main`; m0-011 (depends on m0-005) was the lowest ready feature.
- Completed (branch `sk/awesome-euler-jxk22g`):
  - `cmd/gumption/sim/`: `Profile` (JSON, unknown fields rejected, every value checked against the protocol limits so a loaded profile only yields valid events), `DefaultProfile` (6 task types, 3 queues, 5 Zipf-weighted tenants), `Generator` (Poisson arrivals, log-normal wait and run time from median + p95, failures with a two-frame stack, retries with exponential backoff, revocations while queued, rejections, heartbeats, slow outliers; a min-heap emits events in timestamp order), `MarshalEvent`, `Stream` with optional real-time pacing, `WriterSink` and `HTTPSink` (gzip NDJSON, ≤ 1,000 events and ≤ 1 MB uncompressed per POST, Bearer key).
  - `cmd/gumption/sim.go`: flags `--out --url --key --rate --duration --seed --start --realtime --profile --print-profile`; `gumption sim` in the usage text; `docs/sim.md`; README command.
- Decisions (agent-made, reversible):
  - The sim lives under `cmd/gumption/` (the `cmd` component), not a new `internal/sim` module: the design has no sim module, and a new module would need a human-owned `.go-arch-lint.yml` change. It imports only the `domain` port.
  - `--rate` counts runs enqueued per second (events per run vary). Without `--realtime` the window ends now (a backfill written at once); with it, the window starts now and each event waits for its timestamp. Runs enqueued in the window always finish, so output can extend past it.
  - Event IDs are UUIDv7 from the seeded source (not `platform`'s future ID generator), so the output is byte-identical for the same seed, start, flags and profile. Without `--seed` a time-based seed is used and printed on stderr.
  - Timestamps are written in UTC with microseconds.
- Verification run: `go test ./cmd/gumption/...` (incl. `TestSimWritesSchemaValidNDJSON` running the feature's exact command, 20 repeats with random seeds), `mise exec -- just check` exit 0.
- Review round 1 (fresh subagent): **Revise** (Correctness 1, Reliability 1, others 2). Fixed: `Stream` checks ctx each event, so SIGINT stops a backfill; `--key` no longer takes its default from the environment at flag definition, so `-h` and usage errors never print the key (read from `$GUMPTION_INGEST_KEY` after parsing); the feature-command test prints stderr (seed and start) in failures, plus a pinned-seed run. Also from its optional notes: `--realtime` flushes at most every 2 s (`sim.FlushInterval`) instead of before every wait; an explicit conversion stops FMA fusion in the log-normal sample; clearer error when the default window reaches before 1971; docs say determinism holds per Go version and that `revoke_rate` is per attempt. Not done: logging the rejected count of a 202 answer (the ingest response body does not exist until m1-003).
- Review round 2 (fresh subagent): **Revise** (Correctness 1, others 2). Fixed: on interrupt `Stream` stops between events and flushes the sink with a fresh 5 s timeout (`context.WithoutCancel`), so files end on a complete line and the pending HTTP batch is sent; the reported count is of delivered events (`HTTPSink.Pending` is subtracted). Heartbeats are queued one at a time per attempt (the next is pushed when the previous is popped), so a week-long task with 1 s heartbeats no longer puts 604,800 events per attempt in memory. Tests: `TestStreamInterruptedLeavesCompleteLines`, `TestStreamInterruptedSendsThePendingBatch`, `TestStreamCountsOnlyDeliveredEvents`, `TestHeartbeatsAreQueuedLazily`.
- Review round 3 (fresh subagent): **Revise** (Correctness 1, others 2): every attempt of a run was still simulated when the run was enqueued, so a profile with 100 retries used ~1 KB per event of the whole window (OOM at `--rate=1000`). Fixed: a `retried` event carries the next attempt, which `Next` simulates when it pops it; `TestRetriesAreQueuedLazily`. Measured peak RSS: that profile at `--rate=1000 --duration=1m` (18.1M events) ~240 MB; default profile at `--rate=1000000 --duration=5s` ~2.1 GB; documented in `docs/sim.md`. Also a second Ctrl-C now kills the process during the final flush (`context.AfterFunc(ctx, stop)`), and the docs note that `--realtime` runs until the last run ends.
- Review round 4 (fresh subagent, after merging `main`): **Accept**, all rows 2; CI green on 2d14520 (run 48331128089). Its optional notes: say plainly that a backfill's last events carry future timestamps (added to `docs/sim.md`); a friendlier message or exit 130 on interrupt (left as is: exit 1, "context canceled").
- Lesson for agents: a cancellation test that cancels before the first event proves nothing about what a mid-run interrupt leaves behind; cancel mid-stream and check the output.
- Merged `main` after PR #31 (m0-008) and #33 landed: conflicts in `cmd/gumption/main.go` (both `migrate` and `sim` subcommands kept), README, `claude-progress.md` and `session-handoff.md`.
- Next best step: see `session-handoff.md`.
