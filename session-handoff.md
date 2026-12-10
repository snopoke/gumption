# Session Handoff

## Verified Now

- What is currently working: m0-010 (breaking-change and docs-drift checks) is built on draft PR #38 (branch `sk/awesome-euler-al39vb`). Four review rounds were all **Revise**: (1) doc pointers, (2) bookkeeping, (3) env keys not covered, (4) progress-log lines counted as docs. Each was fixed. The builder stopped after round 4, as its brief requires, so the round-4 fix has not been reviewed. m0-009 (CI) is merged (PR #35).
- What verification actually ran: `just check` exit 0 (it now includes `just contract-canaries`, 21 cases); `scripts/test_contract_checks.py` (35 tests); `just contracts` against main exit 0; manual canaries in a temp worktree (breaking change exit 1, undocumented spec and config changes exit 1, documented spec change exit 0); CI job `contracts` green. Details: `docs/evidence/m0-010/verification.md` and m0-010's `evidence`.

## Changed This Session

- Code or behavior added: `scripts/api_breaking.py`, `scripts/docs_drift.py`, `scripts/contract_base.py`, `scripts/contract_canaries.py`, `scripts/test_contract_checks.py`; recipes `contracts`, `api-breaking`, `docs-drift`, `contract-canaries`; oasdiff 1.42.0 in `mise.toml`.
- Infrastructure or harness changes: CI job `contracts` (`fetch-depth: 0`, `BASE_SHA` = PR base or previous main tip), added to `verify`'s `needs`. `.github/` is human-owned, so the owner merges PR #38.
- Decisions: see Session 019 in `claude-progress.md`. No new human question.

## Broken Or Unverified

- Known defect: none.
- No red canary PR was opened for the contract checks (this session may push only to its own branch). The in-repo canaries and the manual worktree canaries stand in for it.
- Risk for the next session:
  - Docs drift also checks `GUMPTION_*` env keys: adding, removing or renaming one in non-test Go code needs a changed Markdown line naming it. A key built from parts (`"GUMPTION_" + name`) is invisible to it; m1-001 should keep keys derived from the config struct, which the path rule covers.
  - m1-001 must put the config struct in `internal/platform/config.go`, `config_*.go` or `internal/platform/config/`, and write `docs/configuration.md`; plugins put their config struct in `config.go`/`config_*.go`. Anything else needs a `RULES` entry in `scripts/docs_drift.py` first.
  - The drift rules and canaries live in agent-owned `scripts/`. The owner may add `scripts/docs_drift.py`, `scripts/api_breaking.py` and `scripts/contract_canaries.py` to CODEOWNERS (along with `scripts/coverage.py`, `scripts/secrets_canary.py`, raised in session 018).
  - The canary branches `canary/m0-009-*` from session 018 are still on the remote; the owner can delete them.
  - Docker Hub rate-limits pulls in the sandbox: use `mirror.gcr.io/...` and `docker tag` (see `docs/dev/databases.md`).

## Next Best Step

- Resume PR #38: run review round 5 with a fresh reviewer on the head commit. On Accept, set m0-010 to `passing`, point its evidence at the final head and its CI run (the current evidence cites run 48525397712 on 6d22e0a), mark the PR ready, and leave it for the owner to merge (CODEOWNERS: `.github/workflows/ci.yml`). Reviewer optional notes not yet taken: deleting a docs page counts as touching it (intended, and tested); a `GUMPTION_` key built from parts is invisible to the env-key rule.
- Next ready feature after m0-010 merges: m0-012 (M0 exit gate) once its dependencies pass; otherwise the lowest-priority ready feature in `feature_list.json`.
- What must not change: `docs/design.md`, the coverage floors, the lint limits, unless the owner approves.

## Commands

- Startup: `./init.sh` (install mise first: `curl -fsSL https://mise.run | sh`, then put `~/.local/bin` on PATH)
- Verification: `./scripts/verify.sh` (= `mise exec -- just check`)
- CI-only checks locally: `just contracts`, `just test-integration && just coverage origin/main`, `just security`, `just e2e`
