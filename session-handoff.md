# Session Handoff

## Verified Now

- What is currently working: `main` has m0-006 (PR #28) and m0-007 (PR #30), and `./init.sh` passes on it. PR #29 (`claude/m0-006-1796789915`) merges `main` in, keeping `main`'s m0-006. Beyond `main` it adds only the gen-check `claims:` check: a Go file outside `GENERATED_DIRS` with a "Code generated ... DO NOT EDIT" line before its package clause fails `just gen-check`. A leading block comment or CRLF line ends do not hide the claim.
- What verification actually ran: `./init.sh` and `just check` exit 0 on the merged tree; `scripts/test_gen_check.py`; canaries with a plain header and with a header after `/* licence */` (both reported as `claims:`, then removed); three mutations of `false_claims`/`claims_generated`, each caught.

## Changed This Session

- Code or behavior added: `scripts/gen_check.py` (`claims_generated`, `false_claims`), 8 tests in `scripts/test_gen_check.py`, a README line.
- Infrastructure or harness changes: none. #29's duplicate m0-006 was dropped in the merge (Session 015). Session 010 moved to `docs/progress/2026-12.md`.
- Decisions: the owner chose "take main, port extras" for #29's conflicts. Details are in the Session 015 entry of `claude-progress.md`. No new human question.

## Broken Or Unverified

- Known defect: none.
- Unverified path: `just e2e` is not in `just check` or CI (no browser there yet); m0-009's notes say to add it. TypeScript has no 500-line / 80-line limits yet (m0-012 notes).
- Risk for the next session:
  - Two sessions built m0-006 in parallel (#28 and #29). Check open PRs and branches before picking a feature.
  - A project file importing from `web/node_modules` fails `just arch` by design.

## Next Best Step

- PR #29: after the reviewer's Accept and green CI, the builder merges it (agent-owned paths only).
- Then the lowest `priority` `not_started` feature whose dependencies are `passing`: m0-008 (dev dependencies, migrations, integration harness). m0-009 (CI) is unblocked now that m0-007 is merged.
- What must not change: `docs/design.md` and the lint limits, unless the owner approves.

## Commands

- Startup: `./init.sh` (install mise first: `curl -fsSL https://mise.run | sh`, then put `~/.local/bin` on PATH)
- Verification: `./scripts/verify.sh` (= `mise exec -- just check`)
- Focused debug command: `python3 -m unittest scripts/test_gen_check.py && just gen-check`
- Run: `just web-build && go run ./cmd/gumption serve --listen 127.0.0.1:8080`, then open http://127.0.0.1:8080/
- Smoke: `just e2e` (needs Chromium; `PLAYWRIGHT_CHROMIUM_EXECUTABLE` to point at one)
