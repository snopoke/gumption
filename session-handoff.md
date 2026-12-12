# Session Handoff

## Verified Now

- m1-008 (bootstrap auth) is built on `sk/awesome-euler-swtk1f`, draft PR #45. Review is pending (see the PR description for rounds).
- Local verification on the PR head: `./scripts/verify.sh` exit 0; `just test-integration && just coverage origin/main` exit 0 (identity 100%, no module dropped); `just e2e` 11 passed with screenshots in `docs/evidence/m1-008/`. Full table: `docs/evidence/m1-008/verification.md`.
- PR #44 (m1-003 ingest endpoint) is ready and waits on the owner's merge (contract change).

## Changed This Session

- Contract: `/api/v1/auth/setup`, `/signup`, `/login`, `/session` (GET, DELETE).
- Migration `schema/postgres/00003_users_sessions.sql`.
- `internal/metastore`: `UserStore` and `SessionStore` (port and PostgreSQL implementation).
- `internal/identity`: the port (`Principal`, `Authorize`, `Actions`, `Service`) and `local/` (argon2id, sessions, CSRF).
- `internal/api/server`: `auth.go` (the authentication middleware and its route table) and `auth_handlers.go`.
- `cmd/gumption/serve.go`: opens the pool lazily and wires the auth service.
- `web`: `features/auth`, a CSRF header in the API client, an `authenticated` layout route, `input`/`label` components, and `--input` tokens.
- e2e: `web/e2e/serve.sh` (Docker), `signup.setup.ts`, and login/logout tests.

## Broken Or Unverified

- No known defects.
- **Merge with PR #44.** Both PRs edit `api/openapi.yaml`, `internal/api/server/server.go`, `cmd/gumption/serve.go`, `postgres.go`, the generated code, and the bookkeeping files. Whichever merges second needs `git merge origin/main`, then:
  1. Keep both sets of operations in the spec and run `just gen`.
  2. Drop the duplicate `newProblem` (`ingest.go` vs `auth_handlers.go`: identical) and `OpenLazy`.
  3. Add a `routes` entry for `POST /ingest/v1/events` that skips session auth. The ingest handler authenticates the ingest key itself; give `route` a field for it, or treat `ingest:write` like `public` in `authenticate` and keep the key check in intake.
  4. Add `ingest:write` to `identity.Actions()`, or `TestEveryPermissionIsAnAction` fails.
  5. #44's `withAuthorization` strict middleware can stay.
  6. Combine `serverOptions` (auth) with #44's `apiOptions` (ingest).
- Login throttling is not implemented (argon2id only slows brute force).
- `docs/harness/quality-document.md` (human-owned) still says identity is "not built".

## Next Best Step

- If PR #45 is not yet Accepted: finish its review rounds (reviewer = fresh subagent; brief in the builder prompt).
- After the owner merges #44 and #45: m1-004 (ClickHouse `task_events`/`task_runs`; replaces `droppedEvents`). m1-009 (Python SDK) is also ready once m1-003 is merged.
- What must not change without the owner: `docs/design.md`, the coverage floors, the lint limits, CI workflows.

## Commands

- Startup: `./init.sh`. Install mise first: `curl -fsSL https://mise.run | sh`, then put `~/.local/bin` on PATH.
- Verification: `./scripts/verify.sh` (= `mise exec -- just check`).
- Integration and coverage: `dockerd &`; pull `mirror.gcr.io/library/postgres:18-alpine` and `mirror.gcr.io/clickhouse/clickhouse-server:25.8` and tag them `postgres:18-alpine` and `clickhouse/clickhouse-server:25.8` (Docker Hub answers 429 here); then `just test-integration && just coverage origin/main`.
- e2e: same images, then `PLAYWRIGHT_CHROMIUM_EXECUTABLE=/opt/pw-browsers/chromium just e2e`.
