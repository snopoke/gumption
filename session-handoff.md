# Session Handoff

## Verified Now

- What is currently working: m0-011 is `passing` (PR #32). `gumption sim` generates realistic protocol-v1 task events (6 task types, 3 queues, 5 tenants, failures with stacks, retries, revocations, rejections, heartbeats, slow outliers) to stdout, a file (`--out`) or an ingest URL (`--url`, gzip NDJSON batches with a Bearer key). Output is byte-identical for the same `--seed`, `--start`, flags and profile. Docs: `docs/sim.md`.
- What verification actually ran: `go test ./cmd/gumption/...` (the feature's exact command validated line by line against `schema/event.v1.json` and `domain.ParseEvent`), `mise exec -- just check` exit 0. Pointers are in m0-011's `evidence`.

## Changed This Session

- Code or behavior added: `cmd/gumption/sim/` (profile, default profile, generator, run simulation, encoder, sinks, tests), `cmd/gumption/sim.go` + tests, `sim` in the usage text of `cmd/gumption/main.go`.
- Docs: `docs/sim.md`, README command list.
- Infrastructure or harness changes: none. Sessions 011 and 012 moved to `docs/progress/2026-12.md`. `main` (PR #31 m0-008, PR #33) was merged into this branch; conflicts resolved keeping both `migrate` and `sim`.
- Decisions: in the Session 017 entry of `claude-progress.md` (sim under `cmd/`, rate = runs/s, backfill vs `--realtime`, seeded UUIDv7). No new human question.

## Broken Or Unverified

- Known defect: none open. Review rounds 1–3 found and fixed: Ctrl-C ignored during a backfill, the ingest key in `-h` output, a cut-off last line and a dropped batch on interrupt, and heartbeats and retries of a run queued all at once (memory).
- Memory grows with the attempts in flight (rate × time queued and running): ~2.1 GB at the maximum `--rate=1000000` for 5 s (docs/sim.md → Memory).
- Unverified path: `--url` against the real ingest endpoint (m1-003 does not exist yet); covered by `httptest` servers only. `--realtime` is tested with a fake clock, not the wall clock.
- Risk for the next session:
  - Docker is not running in a fresh cloud sandbox. Start it with `dockerd > /tmp/dockerd.log 2>&1 &` before `just db-up` or `just test-integration` (from m0-008).
  - Two sessions have built the same feature before. Check open PRs and branches before picking a feature.

## Next Best Step

- PR #32 (m0-011) has reviewer Accept (round 4) and is merged by the builder once CI is green; if it is still open, check why in its description.
- Then: m0-009 (CI), now ready since m0-008 merged (PR #31). It must also run `just test-integration` (Docker is available on GitHub runners) and `just e2e`. Optional m0-008 reviewer follow-ups are in its `notes`.
- What must not change: `docs/design.md` and the lint limits, unless the owner approves.

## Commands

- Startup: `./init.sh` (install mise first: `curl -fsSL https://mise.run | sh`, then put `~/.local/bin` on PATH)
- Verification: `./scripts/verify.sh` (= `mise exec -- just check`)
- Focused debug command: `go test -count=1 ./cmd/gumption/...`
- Run: `just run sim --duration=5s --seed=1` (NDJSON on stdout); `just run sim --print-profile` for the profile format
