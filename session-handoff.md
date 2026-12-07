# Session Handoff

## Verified Now

- What is currently working: m0-014 is implemented on `sk/youthful-rubin-okwnps` (PR #24, `passing` after reviewer Accept in round 2, ready; the owner merges). `just lint` runs `scripts/lint_constraints.py` after the default golangci-lint run: every Go file `./...` skips (build tag, other GOOS/GOARCH, `testdata/`) is linted under a configuration `go list` confirms, or the run fails naming the file. `just check` is green.
- What verification actually ran: the three m0-014 verification steps, a contradiction canary, three mutations of the script that each fail `lint_canaries.py`. Pointers are in the m0-014 `evidence`.

## Changed This Session

- Code or behavior added: `scripts/lint_constraints.py`, `scripts/test_lint_constraints.py`, 8 cases in `scripts/lint_canaries.py`, one line in the `lint` recipe, README lint section.
- Infrastructure or harness changes: none to human-owned paths. Session 004 moved to `docs/progress/2026-11.md`.
- Decisions: agent decisions are in the Session 009 entry of `claude-progress.md`. No new human question. D-011 (#22) still has no answer.

## Broken Or Unverified

- Known defect: none.
- Unverified path: a file that needs cgo under a non-host GOOS (needs a C cross-compiler; expected to fail by name, not tried).
- Risk for the next session:
  - A package whose Go files are all behind a tag or another GOOS (e.g. only `_windows.go`) fails `just arch`: go-arch-lint deep scan aborts with "build constraints exclude all Go files". `just lint` handles it. Fix is m0-015 (needs `.go-arch-lint.yml`, human-owned). Until then, keep at least one untagged file in each package.
  - Tests behind tags or for other platforms are linted and type-checked, never run.
  - `//go:build ignore` files fail `just lint` by name; give generators their own tag.
  - Hand-written Go under `testdata/` is linted. Put intentionally broken fixtures in temp dirs.
  - PR #24 touches no CODEOWNERS path, but m0-014's `human_gate` asks the owner to approve it, so it is left for the owner to merge. If it is still open, check it for review comments first.

## Next Best Step

- Highest-priority unfinished feature: m0-004 "Event protocol v1 schema and domain event types" (priority 4; m0-003 is merged). m0-015 (priority 5) is ready once m0-014 merges.
- Why it is next: lowest priority number that is ready.
- What counts as passing: the feature's `verification` steps in `feature_list.json`.
- What must not change during that step: `.go-arch-lint.yml`, the lint limits, and `docs/design.md`, unless the owner approves.

## Commands

- Startup: `./init.sh` (install mise first: `curl -fsSL https://mise.run | sh`, then put `~/.local/bin` on PATH)
- Verification: `./scripts/verify.sh` (= `mise exec -- just check`)
- Focused debug command: `mise exec -- just lint`, `mise exec -- python3 scripts/lint_constraints.py <files>`, `mise exec -- just lint-canaries`, `python3 scripts/check_harness.py`
