# Session Handoff

## Verified Now

- What is currently working: on `sk/youthful-gates-hqotha` (PR #21), `just check` rejects the linter-specific suppression comments found so far (gosec, exhaustive, nilerr/staticcheck, revive, contextcheck, makezero, bodyclose, unparam's generated-file check), gosec ignores its own comments, and lint always reads `.golangci.yml` (`--config`). `./init.sh` and `just check` are green.
- What verification actually ran: the six m0-013 verification steps, mutations of the config, rules and script to prove each new canary and test fails, and a contextcheck canary. Pointers are in the m0-013 `evidence`.

## Changed This Session

- Code or behavior added: `scripts/check_nolint.py` (new rejections, `newline=""`), `scripts/lint_canaries.py` (27 cases, `--config`, decoy `.golangci.json`), `scripts/test_lint_guards.py` (main() and justfile tests).
- Infrastructure or harness changes: `.golangci.yml` (human-owned): gosec `nosec: true` and comments. `justfile`: `--config .golangci.yml`. README lint section.
- Decisions: none for the human. Agent decisions are in the Session 007 entry of `claude-progress.md`.
- New feature: m0-014 "Lint files behind build constraints".

## Broken Or Unverified

- Known defect: files that do not build on linux/amd64 without tags are not linted (m0-014).
- Unverified path: none.
- Risk for the next session: PR #21 (m0-013 `passing`, reviewer Accept) touches `.golangci.yml`, so the owner merges it; agents must not. If it is still open, check it for owner review comments first and address them on `sk/youthful-gates-hqotha`.

## Next Best Step

- Highest-priority unfinished feature: m0-003 "Module skeletons with ports and enforced import rules" (depends on m0-002, which is merged).
- Why it is next: lowest priority number that is ready; m0-014 depends on m0-013.
- What counts as passing: the verification steps of m0-003 in `feature_list.json`.
- What must not change during that step: the limits in `.golangci.yml` (80 and 500), the two goroutine exemptions, `docs/design.md`.

## Commands

- Startup: `./init.sh` (install mise first: `curl -fsSL https://mise.run | sh`, then put `~/.local/bin` on PATH)
- Verification: `./scripts/verify.sh` (= `mise exec -- just check`)
- Focused debug command: `mise exec -- just lint`, `mise exec -- just lint-canaries`, `mise exec -- just test`, `python3 scripts/check_harness.py`
- Manual lint canaries go in `cmd/gumption/` (a new directory under `internal/` fails the harness step first). Remove them afterwards.
