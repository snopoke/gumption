# Session Handoff

## Verified Now

- What is currently working: on `sk/awesome-euler-jxk22g`, `gumption sim` generates realistic protocol-v1 task events (6 task types, 3 queues, 5 tenants, failures with stacks, retries, revocations, rejections, heartbeats, slow outliers) to stdout, a file (`--out`) or an ingest URL (`--url`, gzip NDJSON batches with a Bearer key). Output is byte-identical for the same `--seed`, `--start`, flags and profile. Docs: `docs/sim.md`.
- What verification actually ran: `go test ./cmd/gumption/...` (the feature's exact command validated line by line against `schema/event.v1.json` and `domain.ParseEvent`), `mise exec -- just check` exit 0. Pointers are in m0-011's `evidence`.

## Changed This Session

- Code or behavior added: `cmd/gumption/sim/` (profile, default profile, generator, run simulation, encoder, sinks, tests), `cmd/gumption/sim.go` + tests, `sim` in the usage text of `cmd/gumption/main.go`.
- Docs: `docs/sim.md`, README command list.
- Infrastructure or harness changes: none. Session 011 moved to `docs/progress/2026-12.md`.
- Decisions: in the Session 017 entry of `claude-progress.md` (sim under `cmd/`, rate = runs/s, backfill vs `--realtime`, seeded UUIDv7). No new human question.

## Broken Or Unverified

- Known defect: none open. Review rounds 1 and 2 found and fixed: Ctrl-C ignored during a backfill, the ingest key in `-h` output, a cut-off last line and a dropped batch on interrupt, and all heartbeats of a long run queued at once (memory).
- Still memory-heavy by design: every attempt of a run (up to `max_retries` + 1) is simulated when the run is enqueued, so pending events scale with runs in flight × attempts.
- Unverified path: `--url` against the real ingest endpoint (m1-003 does not exist yet); covered by `httptest` servers only. `--realtime` is tested with a fake clock, not the wall clock.
- Risk for the next session:
  - PR #31 (m0-008) waits on the owner and also edits `cmd/gumption/main.go`, `claude-progress.md` (its entry is Session 016) and `docs/progress/2026-12.md`. Whichever PR merges second resolves those conflicts: keep both subcommands and both session entries, and keep only the last 5 sessions.
  - Two sessions have built the same feature before. Check open PRs and branches before picking a feature.

## Next Best Step

- If this PR (m0-011) is not merged yet: finish its review and merge it (agent-owned paths only).
- Then: m0-009 (CI) once the owner merges PR #31 (m0-008); until then no M0 feature is ready (m0-010 and m0-012 depend on m0-009). If nothing is ready, M1 features all depend on m0-012, so the next builder may have nothing to start: say so and stop.
- What must not change: `docs/design.md` and the lint limits, unless the owner approves.

## Commands

- Startup: `./init.sh` (install mise first: `curl -fsSL https://mise.run | sh`, then put `~/.local/bin` on PATH)
- Verification: `./scripts/verify.sh` (= `mise exec -- just check`)
- Focused debug command: `go test -count=1 ./cmd/gumption/...`
- Run: `just run sim --duration=5s --seed=1` (NDJSON on stdout); `just run sim --print-profile` for the profile format
