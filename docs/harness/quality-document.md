# Quality document

Codebase health by product domain and architectural layer. The evaluator
rubric asks "was this PR good?"; this document asks "is the project getting
stronger or weaker?". The gardener updates it after each milestone and every
~10 merged features.

**Grades:** A: verification passing, clean boundaries, agent-legible, stable
tests. B: passing, minor gaps. C: partly working or hard for agents to
understand. D: not working or structurally unsound. `-` means not built yet.

## Product domains

| Domain | Grade | Verification | Agent legibility | Test stability | Key gaps | Last updated |
| --- | --- | --- | --- | --- | --- | --- |
| Ingest and protocol | C | schema/event.v1.json, domain decode/validate, recorded fixtures, schema-agreement test | good: docs/protocol/event-v1.md, domain AGENTS.md | stable | no ingest endpoint, batching or API keys yet (M1) | 2026-12-10 |
| Run stitching and storage | C | merge rules with property tests; migrations behind an advisory lock, integration-tested | good: docs/concepts/runs-and-merge-rules.md, ADR 0003 | stable (integration tests ~10 s/package) | no tables, no stitching pipeline yet | 2026-12-10 |
| Metrics and query | - | - | - | - | - | - |
| Queues, stale, lost | - | - | - | - | - | - |
| Tags | - | - | - | - | - | - |
| Alerting and notifiers | - | - | - | - | - | - |
| Access and identity | - | - | - | - | - | - |
| Web UI | C | tsc strict, ESLint, depcruise, Vitest, Playwright smoke against the real binary | good: web/AGENTS.md | stable | health page only; no `gumption sim` data views yet | 2026-12-10 |
| Python SDK and Celery | - | - | - | - | - | - |
| Docs | C | docs drift check (API, event schema, plugin config, config keys) | dev docs are current (ci, databases, sim) | - | no docs site (Starlight), no getting-started guide | 2026-12-10 |

## Architectural layers

| Layer | Grade | Boundary enforcement | Agent legibility | Key gaps | Last updated |
| --- | --- | --- | --- | --- | --- |
| platform | - | go-arch-lint (port only) | AGENTS.md written | not built | 2026-12-10 |
| domain | B | go-arch-lint (imports only platform) | good | event types, validation and merge rules only (coverage 98.5%); metric definitions not built | 2026-12-10 |
| ingest | - | go-arch-lint (port only) | AGENTS.md written | not built | 2026-12-10 |
| eventstore | C | go-arch-lint, ports vs implementation (ADR 0002) | good | ClickHouse Open/Migrate only; no tables; coverage 72.9%, near the 70% floor | 2026-12-10 |
| metastore | C | go-arch-lint | good | PostgreSQL Open/Migrate, sqlc wiring; no tables | 2026-12-10 |
| query | - | go-arch-lint (port only) | AGENTS.md written | not built | 2026-12-10 |
| identity | - | go-arch-lint (port only) | AGENTS.md written | not built | 2026-12-10 |
| alerting | - | go-arch-lint (port only) | AGENTS.md written | not built | 2026-12-10 |
| notify | - | go-arch-lint (port only) | AGENTS.md written | not built | 2026-12-10 |
| probes | - | go-arch-lint (port only) | AGENTS.md written | not built | 2026-12-10 |
| api | C | go-arch-lint; contract tests (every operation declares x-permission); oasdiff | good | /healthz and /readyz only; no auth middleware | 2026-12-10 |
| web | C | depcruise (no cross-feature imports, network only via src/api), ESLint incl. size limits | good | skeleton only | 2026-12-10 |
| plugins | - | go-arch-lint, docs drift for plugin config | - | not built | 2026-12-10 |

## Harness

| Component | Still needed? | Last simplification test | Notes |
| --- | --- | --- | --- |
| Root AGENTS.md workflow | yes | - | Carried 15 M0 features; human answers needed during M0: D-011 (module imports). D-012 and D-013 raised at the gate, answered 2026-12-11. |
| feature_list.json + check_harness.py | yes | - | M0 features archived to docs/features/M0.json in the gate's PR (#39). |
| Per-module AGENTS.md | yes | - | Most still describe ports with no code; re-check when M1 fills them. |
| Reviewer agent | yes | - | Caught real defects in most M0 PRs (m0-010: 5 rounds, m0-011: 4). |

## Change history

### 2026-11-26

- Harness created; no product code yet. All grades `-`.

### 2026-12-10

- M0 exit gate (m0-012): first real grades. Every built area is C (works,
  guardrailed, little product behaviour yet) except `domain`, B (property
  tests and fixtures; metric definitions not built). Guardrails proven end to
  end by `just canaries` (docs/evidence/m0-012/), except those listed in
  docs/dev/ci.md -> Guardrail canaries (4 fixtures, 5, 7, 8 govulncheck and
  npm audit), which are proven elsewhere or not built. Open: D-012 (which
  guardrails `just check` runs), D-013 (ADR 0002 and 0003 still proposed).

### 2026-12-11

- D-012 (B): `just check` now also runs the contract checks and gitleaks;
  their canaries go through `just check`. D-013 (A): ADR 0002 and 0003
  accepted. No grade changes.
