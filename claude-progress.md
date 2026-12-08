# Progress Log

Read the Current Verified State at the start of every session; update it and
add a session entry before you stop. Only the last 5 sessions stay here
(`check_harness.py` enforces it); older ones move to `docs/progress/YYYY-MM.md`.
(The filename is a harness convention; any agent uses it.)

## Current Verified State

- Repository root: repository checkout root (contains `AGENTS.md`)
- Standard startup path: `./init.sh` (needs mise; installs the toolchain pinned in `mise.toml`)
- Product name: Gumption (binary `gumption`, module `github.com/snopoke/gumption`, repo `snopoke/gumption`, renamed by the owner 2026-11-26).
- Standard verification path: `./scripts/verify.sh` → `mise exec -- just check` (harness, gofmt, go build, vet, lint (incl. lint_constraints), lint-canaries, arch, arch-canaries, test)
- Features passing: 8 / 58 (m0-001, m0-002, m0-013, m0-003, m0-014, m0-004, m0-015 merged in PRs #13, #20, #21, #23, #24, #25, #26; m0-005 on PR #27).
- m0-005: `passing` on PR #27 (`sk/dreamy-knuth-w9f6m8`), reviewer Accept in round 2; agent-owned, so the builder merges. `internal/domain/run.go` holds `Run`, `Merge`, `MergeEvents`; property tests in `run_property_test.go`; rules in `docs/concepts/runs-and-merge-rules.md`.
- Open human decisions: D-011 (#22), which modules every module may import. Default: the design table as written.
- Current blocker: none. Next ready after m0-005: see `feature_list.json` (lowest priority `not_started` with deps passing).

## Session Log

### Session 008

- Date: 2026-12-07
- Goal: m0-003 "Module skeletons with ports and enforced import rules".
- Completed (PR #23, branch `sk/optimistic-babbage-w3x8lx`):
  - `internal/<m>/port.go` (package doc only) and `AGENTS.md` (from the template, about 40 lines) for the 11 Go modules of the design table.
  - `.go-arch-lint.yml` (go-arch-lint 1.19.3, pinned in `mise.toml`): two components per module, `<m>` (root package = port) and `<m>-impl` (`internal/<m>/**`), plus `cmd` and `lint-rules` (`tools/`). `just arch` and `just arch-canaries` are in `just check`.
  - `scripts/arch_canaries.py`: parses the design table, generates a module where every port, implementation and nested implementation (each with an external test file) imports every other one, runs the real config and requires exactly the 1901 predicted violations. Rejects `exclude`/`excludeFiles`; checks unmapped files are reported and `internal/` matches the table. Tests in `scripts/test_arch_canaries.py`.
  - `scripts/check_harness.py`: every `internal/<m>/` needs `port.go`.
  - ADR 0002 (proposed) and D-011 (#22).
- Agent decisions (all in ADR 0002, for the owner to approve with the PR):
  - Root package is the port; implementations are subpackages. Without this, "`eventstore` port" could not be enforced at package level.
  - Every module a cell names is read as its port only, also bare names (`query`, `domain`), which is narrower than the design's wording.
  - `api` "service ports" = ingest, query, identity, alerting, notify, probes. "`ingest` sink" = the `ingest` port.
  - No third-party imports in `platform` or `domain` (domain from its Owns cell, "no I/O").
  - A port lists itself, so its external test package can import it.
- Findings about go-arch-lint 1.19.3 (verified in its source, `holder.go`, `checker_imports.go`):
  - A component does not implicitly allow imports of itself.
  - A file matching two components goes to the one with fewer files, then the longer name. While a module has no subpackage, its root is classified `<m>-impl`, which is why the canary output says `domain-impl`.
  - Imports are checked by exact target path.
  - Deep scan needs type-checked code, so `lint-rules` (build tag) has `deepScan: false` and the canary matrix (full of cycles) runs with deep scan off.
  - `mayDependOn: []` is rejected.
- Verification run: all four m0-003 steps; see its `evidence`. `just check` exit 0. Clean-clone `./init.sh` exit 0. CI `verify` green on f44ccb4.
- Review: round 1 **Block** (Handoff 0: progress, handoff and evidence not updated). It also found two canary holes: `excludeFiles` for tests and `exclude` for a directory both passed. Fixed by adding external test files and nested subpackages to the matrix and rejecting both keys. While fixing, the builder found that a port could not be imported by its own external test package once the module had a subpackage; ports now list themselves. Round 2 **Revise**: a quoted `"exclude":` key passed the regex; `config_problems` now allow-lists the six top-level keys. Round 3: **Accept** (all 2s); the reviewer's extra mutations (YAML alias key, an extra `anyProjectDeps` component) also failed the canary. A later `/code-review` found that `cmd/**` mapped any new command to the all-access component (now `cmd/gumption/**`) and that the canary did not cover `tools/`; both fixed and covered.
- Known risk or unresolved issue: D-011. Until the owner answers, no module but `domain` may import `platform`, so nothing else can log or start goroutines through it.
- Next best step: the owner reviews and merges PR #23 and answers D-011. Then m0-014 or m0-004.

### Session 009

- Date: 2026-12-07
- Goal: m0-014 "Lint files behind build constraints".
- Completed (PR #24, branch `sk/youthful-rubin-okwnps`):
  - `scripts/lint_constraints.py`, run by `just lint` after the default golangci-lint run. Files `go list ./...` does not load get a configuration (GOOS/GOARCH from `go tool dist list`, CGO_ENABLED, fewest custom tags) that satisfies their `//go:build` line and file-name suffix; `go list` must confirm it loads them; then golangci-lint runs on their packages under it. Files nothing loads fail by name.
  - `scripts/lint_canaries.py`: 8 new cases (35 total) through the same code path. `scripts/test_lint_constraints.py`: 18 tests.
- Agent decisions:
  - The script only proposes a configuration; `go list` is the judge. A wrong reading of a constraint can only make the run fail, never skip a file.
  - Preference order: host pair, then other GOOS on the host GOARCH, then `go tool dist list` order; CGO_ENABLED as host default on the host, off elsewhere.
  - The ruleguard rules exemption is read from `.golangci.yml` (`ruleguard.rules`), so adding an exemption needs a human-owned change. As code, each rule is reported `unused`.
  - `testdata/` and `_dir/` files are linted (naming the directory loads them). A future intentionally broken fixture there will fail `just lint`; generate such fixtures in a temp dir, as the canaries do.
  - Every touched path is agent-owned, but the feature's `human_gate` asks the owner to approve the PR, so it is left for the owner to merge.
- Findings: `go-arch-lint` already parses files behind tags and other GOOS (a `_windows.go` and a `//go:build prod` file with a forbidden import were both reported), and `gofmt`/`check_nolint.py` get every file from `_go-files`, so only golangci-lint (with govet and type-checking) needed the extra runs.
- Verification run: see m0-014 `evidence`.
- Review: round 1 **Revise**: `main()`'s handling of a golangci-lint finding had no test (an `if False:` mutation passed everything); `//go:build ignore` made golangci-lint panic instead of a named failure; the handoff dropped the deep-scan risk. Fixed with stub-golangci-lint tests of `main()`, never setting `ignore` as a tag (named failure with a reason), and new backlog item m0-015. Round 2: **Accept** (all 2s); its nit (the ignore reason shown for `... && !ignore`) fixed too.
- Known risk or unresolved issue:
  - A package whose Go files are all behind a tag or another GOOS passes `just lint` but fails `just arch`: go-arch-lint's deep scan aborts ("build constraints exclude all Go files"). Fixing it needs `.go-arch-lint.yml` (human-owned): m0-015.
  - Tagged and other-platform tests are linted and type-checked but not run (`go test ./...` is host-only). A file needing cgo under another GOOS is only tried with CGO_ENABLED=0 and fails by name.
- Next best step: owner merges PR #24; then m0-004 (or m0-015 before the first all-tagged package).

### Session 010

- Date: 2026-12-07
- Goal: m0-004 "Event protocol v1 schema and domain event types".
- Completed (PR #25, branch `sk/eloquent-goodall-hu586n`):
  - `schema/event.v1.json` (JSON Schema 2020-12): every field of the design example, the 8 types, tag limits, stack limits, per-type rules.
  - `schema/fixtures/`: 25 valid, 91 invalid (`invalid/<field>--<reason>.json`; the domain test checks the blamed field).
  - `internal/domain`: `Event`, `EventType`, `ErrorInfo`, `Frame`, `ValidationError`, limit constants; `ParseEvent` (strict decode, then `Validate`); `Validate`; `parseInteger` (any JSON integer spelling, no big-number arithmetic).
  - `internal/ingest/schema_agreement_test.go`: schema (`santhosh-tekuri/jsonschema/v6`, date-time assertion on) and `ParseEvent` on every fixture plus 24,021 single-field mutations.
  - `docs/protocol/event-v1.md`, `schema/fixtures/README.md`, module `AGENTS.md` files.
- Agent decisions (contract choices; the owner reviews them on PR #25 through CODEOWNERS):
  - Unknown fields are accepted and ignored, so a newer SDK can add an optional field without an older server rejecting its events.
  - An event over a limit is rejected, not truncated by the server; SDKs truncate (design: "Stack traces are truncated to 50 frames and 64 KB"). Truncating on the server would make the schema and the validator disagree by design. Cost: a `failed` event from a non-conforming SDK is lost, and its run later shows as stale.
  - Limits the design does not give: identifiers 1–255 characters, `error.message` 8,192, frame fields filename 512 / function, module, context_line 256, `attempt` and `lineno` up to 2^31−1, `duration_ms` up to 2^53−1, fingerprint 1–128.
  - "64 KB" of stack is 64,000 characters (code points) of frame text, from the per-field frame limits; JSON Schema cannot measure bytes. Up to about 256 KB in UTF-8.
  - `error` required on `failed`, allowed on `failed`/`retried`/`rejected` only; `worker_id` required on `started` and `heartbeat` (lost-run detection); `event_id` strictly UUIDv7; `ts` RFC 3339 with an offset, years 1970–9999.
  - Tag limits are checked per event; the per-run limit belongs to the merge rules.
  - The agreement test lives in `internal/ingest`: domain may not import third-party modules, even in tests (`.go-arch-lint.yml`).
  - Numbers `math/big.Rat` cannot read are rejected, as the Go schema validator does: an exponent outside int64 (even for zero; Python `jsonschema` accepts `0e99999999999999999999`), or for a non-zero number an exponent less fraction digits beyond ±1,000,000. No fixture for these, since fixtures must not depend on the validator.
- Verification run: see m0-004 `evidence`. A cross-check with Python `jsonschema` 4.26 (not in CI) agreed on every fixture except Feb 29/30 dates, which it accepts without its optional date-time package, as the schema's description says.
- Review: round 1 **Revise**: `ParseEvent` panicked on `1e9223372036854775807` (int64 overflow in `parseInteger`); zero with an exponent beyond int64 disagreed with the schema; Python-style `$` lets a trailing newline through `event_id`/`ts`; contract choices unrecorded; random order of tag decode errors; two doc nits. All fixed (exponent rejected; `maxLength` 36 and `not: {pattern: "\\n"}`; sorted tags; extreme exponents and trailing newlines added to the mutation set and fixtures).
- Review round 2 **Revise**: `big.Rat` also fails on a non-zero number whose exponent less fraction digits is beyond ±10^6 (~1 MB lines); `parseInteger` now mirrors `ratconv.go` exactly, with `TestSchemaAndDomainAgreeOnHugeExponents`. Stale mutation count in `internal/ingest/AGENTS.md` fixed.
- Review round 3: **Accept** (all 2s; 2.8M fuzz executions and 200,000 random numbers found no disagreement). Its notes: the huge-exponent test adds ~9 s to `just check`; `decodeStack` decodes every frame before the 50-frame check (linear, bounded by the 1 MB body; the intake feature may check the count first).
- After Accept, an owner-run `/code-review high --fix` (2026-12-08): tag-key errors quote at most 64 characters; `decodeTags`/`decodeStack` check the count limits before decoding entries; the huge-exponent test asserts expected verdicts, not just agreement; `Validate` doc lists the real check order. Owner decision (2026-12-08): leave the contract as is; the 1970–9999 `ts` year range is checked on the written year, so `9999-12-31T23:59:59-01:00` is year 10000 in UTC (Go JSON marshalling fails) and `1970-01-01T00:00:00+23:59` is before the epoch. Handed to m1-003 (intake) in its `notes`.
- Lessons for agents: when one side of an agreement test is a library, read the library's parser for its limits (here `math/big/ratconv.go`) instead of probing; two rounds went to number edge cases. The mutation test found a real drift during development (the schema's `ts` pattern allowed years before 1970). Its value list must include extreme inputs (huge exponents); round 1 found what it lacked.
- Known risk or unresolved issue: `Frame.Lineno` 0 and `InApp` false also mean absent (noted in `internal/domain/AGENTS.md` for the fingerprint feature).
- Next best step: the owner reviews and merges PR #25; then m0-015.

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
