# m0-010 verification

Breaking-change and docs-drift checks. Run on branch `sk/awesome-euler-al39vb`
(PR #38) on 2026-12-10, with the toolchain from `mise.toml` (oasdiff 1.42.0).

## 1. oasdiff against main fails on breaking changes under /api/v1

- `just api-breaking` on the branch: exit 0, "no breaking change to
  api/openapi.yaml against d6c731ca32c6" (main).
- CI job `contracts` on 6d22e0a: success (run 48525397712).
- Manual canary in a temporary worktree: the spec plus the canary endpoint
  `/api/v1/canaries` committed as the base, then its optional `colour`
  parameter made required. `just api-breaking HEAD` exit 1:
  `[request-parameter-became-required] in API GET /api/v1/canaries`.
- `scripts/test_contract_checks.py` `ApiBreaking`: removed versioned endpoint
  fails; unchanged, unversioned-path change and a new spec pass; a deleted or
  invalid spec fails; a `.oasdiff.yaml` (in the repo root and next to the
  spec) plus `$OASDIFF_CONFIG` cannot switch it off.

## 2. Docs drift maps contract paths to docs pages, unit-tested

- `scripts/test_contract_checks.py` `Rules`, `DocsDrift`, `ResolveBase`.
- Manual canaries in a temporary worktree:
  - `api/openapi.yaml` summary edited, no docs: `just docs-drift HEAD` exit 1,
    "api/openapi.yaml (API contract) changed, but docs/api/* did not"; with a
    line added to `docs/api/conventions.md`: exit 0.
  - a new `internal/platform/config.go` without docs: `just docs-drift` exit 1,
    "internal/platform/config.go (configuration keys) changed, but
    docs/configuration.md did not".
  - `GUMPTION_INGEST_KEY` renamed to `GUMPTION_SIM_KEY` in
    `cmd/gumption/sim.go`, no docs: `docs_drift.py --base HEAD` exit 1 (both
    keys named). This passed before review round 3 added the
    environment-key rule.
- Against main, this branch passes: it changes `docs/api/conventions.md`
  but not `api/openapi.yaml`.

## 3. Canaries

`just contract-canaries` (in `just check`): "21 cases behaved as expected".
API: versioned endpoint removed, ingest endpoint removed, optional parameter
made required, response property removed (each must fail); no change, an
optional parameter added, an unversioned path removed (each must pass).
Drift: a `GUMPTION_*` environment key renamed in Go code without (fails)
and with (passes) a docs line naming it; each of the six contract paths (two plugin ports) without its docs (fails) and with it
(passes). `Canaries` tests prove a weakened oasdiff call (no `--fail-on`, a
path filter that misses versioned paths) or a dropped rule turns them red.

Separate red canary PRs were not opened: this session may push only to its
own branch, and the spec has no versioned endpoint yet for a real PR to
break.
