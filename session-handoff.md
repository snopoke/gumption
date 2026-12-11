# Session Handoff

## Verified Now

- m1-002 (projects and hashed ingest keys) is `passing`. Review round 3 gave **Accept** on 375e4ea, after Revise in rounds 1 and 2. PR #43 is marked ready. The PR touches human-owned paths (the migration, `.github/workflows/ci.yml`, `docs/design.md`, `docs/adr/`, `docs/harness/`), so the owner merges it.
- The same PR applies the owner's answers D-012 (B) and D-013 (A).
- Verification run: `just check` exit 0, now with contracts and gitleaks. `just test-integration && just coverage origin/main` exit 0 (metastore 88.4-88.5%). CI run 48856076515 green on 375e4ea. D-012 canaries 5/5 ok (`docs/evidence/m1-002/verification.md`).

## Changed This Session

- Code: `internal/metastore` (port: `ProjectStore`, `IngestKeyStore`; adapter: `postgres.Store`), `schema/postgres/00002_projects_ingest_keys.sql`, sqlc queries and overrides, and the `github.com/google/uuid` dependency.
- Harness and CI (D-012): `just check` = previous recipes + `contracts` + `secrets`. CI's `check` job fetches the full history and sets `BASE_SHA`. The `contracts` job is removed, and `security` runs only govulncheck and npm audit. `scripts/canaries.py` gates are `check` (with `BASE_SHA`) and coverage.
- Decisions: D-012 and D-013 are recorded as decided (`DECISIONS.md`, `docs/decisions/archive.md`). Their issues #40 and #41 are closed with a comment that links PR #43.

## Broken Or Unverified

- No known defects.
- `just check` now needs git history: `origin/main` (or `$BASE_SHA`) for the contract checks, and the commits for gitleaks. A tarball or a shallow clone fails `contracts` with "no base", by design.
- Docker Hub returns 429 in this sandbox. Pull the images from `mirror.gcr.io` and tag them with the compose names (see claude-progress.md).
- The full `just canaries` (22 cases, needs Docker) was not rerun. Only the control, go-lint and the 3 canaries that moved gates were run.

## Next Best Step

- If PR #43 is still open, it waits on the owner's merge. Do not stack m1-003 on it until it merges: m1-003 depends on m1-002 being `passing`.
- After the merge, the next feature is m1-003 (ingest endpoint). It changes `api/openapi.yaml` (human-owned). It uses `IngestKeyStore.AuthenticateIngestKey`.
- `docs/design.md` -> M0 exit gate still says "`just check` runs every guardrail" (historical; reviewer note, left for an owner docs change).
- What must not change without the owner: `docs/design.md`, the coverage floors, and the lint limits.

## Commands

- Startup: `./init.sh`. Install mise first: `curl -fsSL https://mise.run | sh`, then put `~/.local/bin` on PATH.
- Verification: `./scripts/verify.sh` (= `mise exec -- just check`).
- CI-only checks, run locally: `just test-integration && just coverage origin/main` (Docker: start it with `dockerd &`), `just vulncheck npm-audit`, `just e2e`.
