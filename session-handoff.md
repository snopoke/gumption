# Session Handoff

## Verified Now

- What is currently working: m0-010 (breaking-change and docs-drift checks) is `passing` on PR #38 (branch `sk/awesome-euler-al39vb`). Review round 5 (fresh subagent) on d330a23: **Accept**, all rows 2. The PR is ready for review and waits on the owner's merge, because it touches `.github/workflows/ci.yml` (CODEOWNERS).
- What verification actually ran: `./init.sh` exit 0 on d330a23 (includes `just contract-canaries`, 21 cases, and `scripts/test_contract_checks.py`, 35 tests); CI run 48530115036 green on all 6 jobs; the reviewer re-ran `just api-breaking`/`just docs-drift` against main (exit 0) and manual canaries in a throwaway clone. Details: `docs/evidence/m0-010/verification.md` and m0-010's `evidence`.

## Changed This Session

- Code or behavior added: none (bookkeeping only: m0-010 `passing`, evidence, progress log Session 020, Session 015 moved to `docs/progress/2026-12.md`).
- Infrastructure or harness changes: none.
- Decisions: none new. No new human question.

## Broken Or Unverified

- Known defect: none.
- Risk for the next session:
  - PR #38 is human-owned. Until the owner merges it, `main` still shows m0-010 `in_progress` with owner `sk/awesome-euler-al39vb`; do not start m0-010 again, and do not treat #38 as an idle agent PR to resume (it is ready, not a draft).
  - Docs drift's env-key rule: keys built from parts (`"GUMPTION_" + name`) are invisible; `MYGUMPTION_FOO` and keys named only in Go comments count (false positives only). m1-001 must keep the config struct in `internal/platform/config*.go` or `internal/platform/config/` and write `docs/configuration.md`.
  - Owner options (not decisions): add `scripts/api_breaking.py`, `docs_drift.py`, `contract_base.py`, `contract_canaries.py` (and `coverage.py`, `secrets_canary.py`) to CODEOWNERS; the `canary/m0-009-*` branches can be deleted.
  - Docker Hub rate-limits pulls in the sandbox: use `mirror.gcr.io/...` and `docker tag` (see `docs/dev/databases.md`).

## Next Best Step

- Next ready feature: the lowest-priority `not_started` feature whose `depends_on` are all `passing` on `main`. m0-012 (M0 exit gate) needs m0-010 merged first; if #38 is not merged yet, pick the next ready feature outside M0 (check `feature_list.json`).
- What must not change: `docs/design.md`, the coverage floors, the lint limits, unless the owner approves.

## Commands

- Startup: `./init.sh` (install mise first: `curl -fsSL https://mise.run | sh`, then put `~/.local/bin` on PATH)
- Verification: `./scripts/verify.sh` (= `mise exec -- just check`)
- CI-only checks locally: `just contracts`, `just test-integration && just coverage origin/main`, `just security`, `just e2e`
