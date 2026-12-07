# Session Handoff

## Verified Now

- What is currently working: m0-003 is `passing` (reviewer Accept, round 3) on `sk/optimistic-babbage-w3x8lx` (PR #23, ready, waiting for the owner to merge). On that branch, the 11 Go modules of the design table exist under `internal/` with `port.go` and `AGENTS.md`. `just arch` (go-arch-lint, `.go-arch-lint.yml`) rejects any import the design's "May import" column does not allow, and any Go file outside every component. `just arch-canaries` proves the config matches the design table exactly. `./init.sh` and `just check` are green.
- What verification actually ran: the four m0-003 verification steps, eight mutations of `.go-arch-lint.yml` that each made `arch-canaries` fail, a clean-clone `./init.sh`, and CI. Pointers are in the m0-003 `evidence`.

## Changed This Session

- Code or behavior added: `internal/*/port.go` and `AGENTS.md`, `scripts/arch_canaries.py` and its tests, a `port.go` rule in `scripts/check_harness.py`, and the `arch` and `arch-canaries` recipes in `just check`.
- Infrastructure or harness changes: `.go-arch-lint.yml` (human-owned, new), ADR 0002 (proposed), go-arch-lint 1.19.3 pinned in `mise.toml`, and a README section on module boundaries.
- Decisions: D-011 opened (#22): may every module import `platform` (and `domain`)? Default: the table as written. Agent decisions are in the Session 008 entry of `claude-progress.md` and in ADR 0002.

## Broken Or Unverified

- Known defect: none.
- Unverified path: deep scan (`allow.deepScan`) runs on the real tree only. The canary matrix has import cycles, so it runs with deep scan off.
- Risk for the next session:
  - PR #23 touches human-owned paths (`.go-arch-lint.yml`, `docs/adr/`, `scripts/check_harness.py`, `internal/identity/`), so the owner merges it. If it is still open, check it for the owner's review comments first and address them on this branch.
  - For m0-014: `allow.deepScan: true` in `.go-arch-lint.yml` makes `just arch` abort ("build constraints exclude all Go files", "deep scan requires fully type-checked code") on any package whose Go files are all behind a build tag or another GOOS. `tools/ruleguard` has `deepScan: false` for that reason. Expect this when adding tagged canaries.
  - Read D-011 (#22) for an answer. If the answer is B or C, add `commonComponents` to `.go-arch-lint.yml`, update the canary expectations and `docs/design.md` (both human-owned), then update the module `AGENTS.md` files.

## Next Best Step

- Highest-priority unfinished feature: m0-014 "Lint files behind build constraints" (priority 4, depends on m0-013, which is merged), or m0-004 "Event protocol v1 schema and domain event types" (priority 4, needs m0-003 `passing`).
- Why it is next: these are the lowest priority numbers that are ready or nearly ready.
- What counts as passing: the feature's `verification` steps in `feature_list.json`.
- What must not change during that step: `.go-arch-lint.yml`, the lint limits, and `docs/design.md`, unless the owner approves.

## Commands

- Startup: `./init.sh` (install mise first: `curl -fsSL https://mise.run | sh`, then put `~/.local/bin` on PATH)
- Verification: `./scripts/verify.sh` (= `mise exec -- just check`)
- Focused debug command: `mise exec -- just arch`, `mise exec -- just arch-canaries`, `mise exec -- just lint`, `python3 scripts/check_harness.py`
- A new Go package outside `internal/<m>/`, `cmd/` and `tools/` fails `just arch` until `.go-arch-lint.yml` (human-owned) has a component for it.
