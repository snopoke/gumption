# Session Handoff

## Verified Now

- What is currently working: m0-009 (CI pipeline) is `passing` on PR #35 (reviewer Accept in round 3, CI green); the owner merges it (CODEOWNERS). CI has five jobs: `check` (`./init.sh`), `integration` (`just test-integration` + coverage gate), `e2e` (Playwright smoke + screenshots artifact), `security` (gitleaks, govulncheck, npm audit high+), and `verify` (required; passes only if all four pass). Docs: `docs/dev/ci.md`.
- What verification actually ran: `just check` exit 0; `just coverage origin/main` (all floors met, none dropped); `just secrets`, `just vulncheck`, `just npm-audit` clean; `scripts/test_secrets_canary.py` (3 tests); CI run 48378366892 on 4b1aceb green on all five jobs (later commits change docs, bookkeeping and test output only); canary PRs #36 (failing test) and #37 (coverage drop) went red and are closed. Pointers in m0-009's `evidence`.

## Changed This Session

- Code or behavior added: `.github/workflows/ci.yml`, `scripts/coverage.py` (+ tests), `scripts/secrets_canary.py` (scans with the project's `.gitleaks.toml`/`.gitleaksignore`, so an allowlist-everything config turns it red; tests in `scripts/test_secrets_canary.py`), `just` recipes `test-integration` (now writes `.coverage/integration.out`), `coverage [ref]`, `security`, `secrets`, `vulncheck`, `npm-audit`; govulncheck `tool` in `go.mod`; gitleaks in `mise.toml`; `.gitleaksignore`.
- Infrastructure or harness changes: `.github/CODEOWNERS` gains `/.gitleaksignore` and `/.gitleaks.toml`. Session 013 moved to `docs/progress/2026-12.md`.
- Decisions: Session 018 entry of `claude-progress.md`. No new human question.

## Broken Or Unverified

- Known defect: none.
- The canary branches `canary/m0-009-red-1796841184` and `canary/m0-009-coverage-1796841197` are still on the remote: the sandbox proxy refuses branch deletion (403). The owner can delete them.
- Risk for the next session:
  - PR #35 touches `.github/` (human-owned): the owner merges it. Until then `main` CI still runs only `./init.sh`.
  - Docker Hub rate-limits image pulls in the cloud sandbox (429). Pull from `mirror.gcr.io/library/postgres:18-alpine` and `mirror.gcr.io/clickhouse/clickhouse-server:25.8` and `docker tag` them to the names in `compose.yaml`. Start Docker with `dockerd > /tmp/dockerd.log 2>&1 &`.
  - The coverage ratchet is strict (one decimal per module): new code in a module needs tests at least as good as the module's current percentage.

## Next Best Step

- If PR #35 is still open, it is waiting on the owner's merge (CODEOWNERS); its description has the reviewer verdict.
- Next ready feature: the lowest-priority `not_started` feature in `feature_list.json` whose dependencies pass. Features that depend on m0-009 must wait for #35 to merge.
- Owner choice raised by the reviewer (optional): `scripts/coverage.py` (the floors) and `scripts/secrets_canary.py` are agent-editable; the owner may add them to CODEOWNERS.
- What must not change: `docs/design.md`, the coverage floors, and the lint limits, unless the owner approves.

## Commands

- Startup: `./init.sh` (install mise first: `curl -fsSL https://mise.run | sh`, then put `~/.local/bin` on PATH)
- Verification: `./scripts/verify.sh` (= `mise exec -- just check`)
- CI-only checks locally: `just test-integration && just coverage origin/main`, `just security`, `just e2e`
