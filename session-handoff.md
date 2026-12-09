# Session Handoff

## Verified Now

- What is currently working: on PR #29 (`claude/m0-006-1796789915`): `api/openapi.yaml` (OpenAPI 3.1) with `/healthz`, `/readyz` and the shared conventions; `just gen` regenerates `internal/api/gen`; `just gen-check` (part of `just check`) fails on any drift; `gumption serve --addr` answers `/healthz` 200 and shuts down on SIGTERM. D-011 option C is applied on the same branch. `just check` is green.
- What verification actually ran: all five m0-006 steps (pointers in its `evidence`), plus gen-check canaries for a hand-edited generated file, a hand-written file claiming the generated header, and a spec change without regenerating.

## Changed This Session

- Code or behavior added: `api/openapi.yaml`, `internal/api/{port.go,contract_test.go}`, `internal/api/gen/`, `internal/api/httpapi/`, `cmd/gumption/serve.go`, `scripts/gen_check.py`, `justfile` (`gen`, `gen-check`), `docs/api/conventions.md`.
- Infrastructure or harness changes: D-011 C applied in `docs/design.md`, `.go-arch-lint.yml`, `scripts/arch_canaries.py` (+ tests), module `AGENTS.md` files and ADR 0002. Issue #22 is closed. Session 008 moved to `docs/progress/2026-12.md`.
- Decisions: in the Session 013 entry of `claude-progress.md`. No new human question.

## Broken Or Unverified

- Known defect: none.
- Unverified path: `/readyz` with real checks. None are registered yet; the store features add theirs as `api.ReadinessCheck`.
- Risk for the next session:
  - PR #29 touches human-owned paths, so only the owner can merge it. Until it merges, `main` still enforces the old import table (no `platform` outside `domain`).
  - m0-007 must add the TypeScript client to `just gen`. If that client's header is not the Go one, teach `scripts/gen_check.py` to recognise it, or orphans of that kind go undetected.
  - The pagination and timestamp conventions have no automated check until the first list endpoint exists.

## Next Best Step

- If PR #29 is waiting for review: act on the reviewer's verdict (recorded in the PR description). After Accept, the owner merges it.
- m0-007 depends on m0-006. While #29 is open, take the next ready feature in `feature_list.json` that does not depend on m0-006.
- What must not change: `docs/design.md`, `api/openapi.yaml` and the lint limits, unless the owner approves.

## Commands

- Startup: `./init.sh` (install mise first: `curl -fsSL https://mise.run | sh`, then put `~/.local/bin` on PATH)
- Verification: `./scripts/verify.sh` (= `mise exec -- just check`)
- Focused debug commands: `just gen-check`; `go test -count=1 -cover ./internal/api/... ./cmd/...`; `just run serve --addr 127.0.0.1:8080`
