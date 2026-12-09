# Session Handoff

## Verified Now

- What is currently working: m0-007 is `passing` (reviewer Accept in round 2) on PR #30; on `claude/m0-007-1796804411`, `web/` is a React 19 + TypeScript strict SPA (Vite, TanStack Router + Query, Tailwind v4, shadcn/ui) that reaches the server only through the client generated from `api/openapi.yaml`. `gumption serve` serves it at `/` (embedded with `go:embed`) and the API at `/api/`, `/ingest/`, `/healthz`, `/readyz`. `just check` (now with `web-deps` and `web-check`) is green; `just e2e` (Playwright) passes.
- What verification actually ran: the five m0-007 verification steps (pointers in its `evidence`), drift-check canaries for the TS client, web lint canaries with rules weakened, clean-clone `./init.sh`.

## Changed This Session

- Code or behavior added: `web/` (app, `embed.go` + tests, ESLint, dependency-cruiser, lint canaries, Playwright smoke), `routes` in `cmd/gumption/serve.go`, TS client in `just gen` and `scripts/gen_check.py`, `just web-*` and `just e2e` recipes, `web/AGENTS.md`, README.
- Infrastructure or harness changes: `go.mod` `ignore ./web/node_modules`; `scripts/arch.py` checks a copy without `node_modules` when it holds Go files; `.go-arch-lint.yml` component `web`; arch canaries cover it (+2 build cases); CODEOWNERS adds the web lint and tsconfig files; `init.sh` uses `just web-deps`. Session 009 moved to `docs/progress/2026-12.md`.
- Decisions: in the Session 014 entry of `claude-progress.md`. No new human question.

## Broken Or Unverified

- Known defect: none.
- Unverified path: `just e2e` is not in `just check` or CI (no browser there yet); m0-009's notes say to add `npx playwright install --with-deps chromium` and run it. TypeScript has no 500-line / 80-line limits yet (m0-012 notes).
- Risk for the next session:
  - An npm package with Go files that import a third-party Go module is still fine (copies drop `node_modules`), but a project file importing from `web/node_modules` fails `just arch` by design.
  - The PR touches human-owned paths (`.go-arch-lint.yml`, `.github/CODEOWNERS`, `web/.dependency-cruiser.cjs`, `web/eslint.config.js`, `web/tsconfig*.json`); only the owner merges it.
  - Two sessions built m0-006 in parallel (#28 and #29). Check open PRs and branches before picking a feature.

## Next Best Step

- PR #30 (m0-007) is merged. PR #29 now holds only the gen-check `claims:` addition (Session 015). After the reviewer's Accept the builder merges it, since it touches agent-owned paths only.
- Then the lowest `priority` `not_started` feature whose dependencies are `passing`: m0-008 (dev dependencies, migrations, integration harness). m0-009 (CI) is unblocked now that m0-007 is merged.
- What must not change: `docs/design.md` and the lint limits, unless the owner approves.

## Commands

- Startup: `./init.sh` (install mise first: `curl -fsSL https://mise.run | sh`, then put `~/.local/bin` on PATH)
- Verification: `./scripts/verify.sh` (= `mise exec -- just check`)
- Focused debug command: `just web-check && go test -count=1 ./web/ ./cmd/gumption/ && just gen-check`
- Run: `just web-build && go run ./cmd/gumption serve --listen 127.0.0.1:8080`, then open http://127.0.0.1:8080/
- Smoke: `just e2e` (needs Chromium; `PLAYWRIGHT_CHROMIUM_EXECUTABLE` to point at one)
