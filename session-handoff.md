# Session Handoff

## Verified Now

- What is currently working: m0-006 is `passing` (reviewer Accept in round 2) on PR #28; on `claude/m0-006-1796775594`, `api/openapi.yaml` (3.1) defines `/healthz`, `/readyz` and the shared conventions; `just gen` generates the strict server into `internal/api/gen`; `internal/api/server` serves it; `gumption serve` answers `curl localhost:8080/healthz` with 200. `just check` (now with `gen-check`) is green.
- What verification actually ran: the five m0-006 verification steps (pointers in its `evidence`), plus canaries for gen-check (hand edit, spec edit without regenerating), x-permission and response validation.

## Changed This Session

- Code or behavior added: `api/openapi.yaml`, `api/oapi-codegen.yaml`, `internal/api/{port.go,contract_test.go,gen/,server/}`, `cmd/gumption/serve.go`, `scripts/gen_check.py` (+ tests), `just gen` and `just gen-check`, `docs/api/conventions.md`.
- Infrastructure or harness changes: `just check` runs `gen-check` second. oapi-codegen is pinned by a `tool` directive in `go.mod`. D-011 applied (design table, `.go-arch-lint.yml`, arch canaries, ADR 0002, module `AGENTS.md`). Session 008 moved to `docs/progress/2026-12.md`.
- Decisions: in the Session 013 entry of `claude-progress.md` and in `docs/api/conventions.md`. No new human question.

## Broken Or Unverified

- Known defect: none.
- Unverified path: `/readyz` has no real check registered yet (no store exists).
- Risk for the next session:
  - `gumption serve` has no graceful shutdown; the first long-running worker should add a supervised goroutine helper to `internal/platform` and use it here.
  - kin-openapi's OpenAPI 3.1 support is partial; check that new 3.1-only constructs load and generate.
  - oapi-codegen prunes unused components, so the pagination and time types appear in Go only when an operation uses them.
  - The PR touches human-owned paths (`api/openapi.yaml`, `docs/design.md`, `.go-arch-lint.yml`, `docs/adr/`); only the owner merges it.

## Next Best Step

- If PR #28 (m0-006) is still open: wait for the owner's merge; do not merge it. After it merges, close D-011's issue #22 (DECISIONS.md step 2): the answer was recorded and applied in #28, but the issue was left open until the change reaches `main`.
- Then the lowest `priority` `not_started` feature in `feature_list.json` whose dependencies are `passing` (m0-008 per the brief; m0-007 web skeleton needs #28 merged).
- What must not change: `docs/design.md` and the lint limits, unless the owner approves.

## Commands

- Startup: `./init.sh` (install mise first: `curl -fsSL https://mise.run | sh`, then put `~/.local/bin` on PATH)
- Verification: `./scripts/verify.sh` (= `mise exec -- just check`)
- Focused debug command: `go test -count=1 -cover ./internal/api/... ./cmd/gumption/ && just gen-check`
- Run: `go run ./cmd/gumption serve --listen 127.0.0.1:8080` then `curl -i localhost:8080/healthz`
