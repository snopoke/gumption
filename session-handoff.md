# Session Handoff

## Verified Now

- What is currently working: m0-008 is `passing` (reviewer Accept, round 1) on PR #31, branch `sk/awesome-euler-8y3ob9`. On it, `compose.yaml` starts PostgreSQL 18 and ClickHouse 25.8, with ClickHouse in low-memory mode. `gumption migrate` applies the embedded goose migrations of `schema/postgres` and `schema/clickhouse` behind a PostgreSQL advisory lock. sqlc output is in `internal/metastore/postgres/sqlcgen`, covered by `just gen-check`. `just test-integration` runs testcontainers round trips and the concurrent-migrator tests. `just check` is green.
- What verification actually ran: the five m0-008 verification steps (pointers in its `evidence`, details in `docs/evidence/m0-008/verification.md`), the mutation checks (no-op lock, stale sqlc output), and two real `gumption migrate` processes started together.

## Changed This Session

- Code or behavior added: `cmd/gumption/migrate.go`, `internal/metastore/postgres` (+ `pgtest`, `sqlcgen`, `queries`), `internal/eventstore/clickhouse` (+ `chtest`), `schema/embed.go` and the first migrations, `compose.yaml`, `deploy/clickhouse/`, `sqlc.yaml`.
- Infrastructure or harness changes: `just gen` runs sqlc, and `scripts/gen_check.py` adds the sqlcgen directory. New `just test-integration|db-up|db-down|migrate`. sqlc is pinned in `mise.toml`. `.go-arch-lint.yml` has a `schema` component that only `cmd` may import; `scripts/arch_canaries.py` covers it. ADR 0003 is proposed. Session 011 moved to `docs/progress/2026-12.md`.
- Decisions: in the Session 016 entry of `claude-progress.md`. No new human question.

## Broken Or Unverified

- Known defect: none.
- Unverified path: neither `just test-integration` nor `just e2e` runs in CI yet (m0-009). Migrations are not applied at `serve` startup yet; no feature gives `serve` a database so far.
- Risk for the next session:
  - Docker is not running in a fresh cloud sandbox. Start it with `dockerd > /tmp/dockerd.log 2>&1 &` before `just db-up` or `just test-integration`.
  - PR #31 touches human-owned paths (`schema/`, `.go-arch-lint.yml`, `docs/adr/0003-...`). Only the owner merges it. m0-009 depends on m0-008 being `passing` on main.

## Next Best Step

- The owner reviews and merges PR #31. Optional reviewer follow-ups are in the m0-008 `notes`. After that, m0-009 (CI), which must also run `just test-integration` (Docker is available on GitHub runners) and `just e2e`.
- What must not change: `docs/design.md` and the lint limits, unless the owner approves.

## Commands

- Startup: `./init.sh` (install mise first: `curl -fsSL https://mise.run | sh`, then put `~/.local/bin` on PATH)
- Verification: `./scripts/verify.sh` (= `mise exec -- just check`)
- Databases: `just db-up && just migrate`; `just db-down -v` to reset
- Integration: `just test-integration` (needs Docker)
- Focused debug command: `go test -tags integration -count=1 -v ./internal/metastore/postgres/`
