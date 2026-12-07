# Session Handoff

## Verified Now

- What is currently working: on `feat/m0-002-strict-lint` (PR #20), `just check` runs the strict golangci-lint preset, the lint canaries and the suppression guard, as well as the earlier steps. `./init.sh` is green.
- What verification actually ran: the three m0-002 verification steps, canaries for each rule and limit, mutations of the config and rules to prove the canaries fail, and six reviewer-agent rounds (the last one Accept). CI `verify` is green on b5193ef. Pointers are in the m0-002 `evidence`.

## Changed This Session

- Code or behavior added: `cmd/gumption` exits 1 when writing to stdout or stderr fails.
- Infrastructure or harness changes:
  - `.golangci.yml`, `tools/ruleguard/rules.go` (both human-owned; `.github/CODEOWNERS` gained `/tools/ruleguard/`).
  - `justfile`: `lint` and `lint-canaries`, both part of `check`.
  - `scripts/lint_canaries.py`, `scripts/check_nolint.py`, `scripts/test_lint_guards.py`.
  - `go.mod`/`go.sum`: `github.com/quasilyte/go-ruleguard/dsl`, needed by golangci-lint to load the custom rules. Do not tidy it away.
- Decisions: none for the human. Agent decisions are in the Session 006 entry of `claude-progress.md`.
- New feature: m0-013 "Close remaining lint suppression routes".

## Broken Or Unverified

- Known defect: comments such as `#nosec`, `//exhaustive:ignore` and `//lint:ignore` silence their linter with no name or reason, and a `.golangci.json` would shadow `.golangci.yml`. m0-013 covers both.
- Unverified path: none.
- Risk for the next session: PR #20 touches human-owned paths, so the owner merges it; agents must not. Until it is merged, `main` has no lint step and m0-013 and m0-003 (both depend on m0-002) should not start from `main`. If PR #20 is still open, check it for owner review comments first and address them on `feat/m0-002-strict-lint`.

## Next Best Step

- Highest-priority unfinished feature: m0-013, then m0-003 "Module skeletons with ports and enforced import rules". They share priority 3; do m0-013 first.
- Why it is next: it closes the gaps the last review of m0-002 found, before more Go code arrives.
- What counts as passing: the verification steps of m0-013 in `feature_list.json`.
- What must not change during that step: the limits in `.golangci.yml` (80 and 500), the two goroutine exemptions, `docs/design.md`.

## Commands

- Startup: `./init.sh` (install mise first: `curl -fsSL https://mise.run | sh`, then put `~/.local/bin` on PATH)
- Verification: `./scripts/verify.sh` (= `mise exec -- just check`)
- Focused debug command: `mise exec -- just lint`, `mise exec -- just lint-canaries`, `mise exec -- just test`, `python3 scripts/check_harness.py`
- Manual lint canaries go in `cmd/gumption/` (a new directory under `internal/` fails the harness step first). Remove them afterwards.
