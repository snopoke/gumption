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
- Features passing: 6 / 58 (m0-001, m0-002, m0-013, m0-003, m0-014 merged in PRs #13, #20, #21, #23, #24; m0-004 on PR #25).
- m0-004: `passing` on PR #25, reviewer Accept, ready for the owner to merge (`sk/eloquent-goodall-hu586n`): `schema/event.v1.json`, fixtures in `schema/fixtures/`, `domain.ParseEvent`/`domain.Validate`, and an agreement test in `internal/ingest`. Touches `/schema/` (human-owned): the owner merges.
- Open human decisions: D-011 (#22), which modules every module may import. Default: the design table as written.
- Current blocker: none. After m0-004: m0-015 (priority 5, ready).

## Session Log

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
