# Session Handoff

## Verified Now

- What is currently working: m0-012 (M0 exit gate) is `passing` on PR #39, branch `sk/awesome-euler-75avwo`; review round 3 **Accept**, M0 rubric verdict **Accept**. `just canaries` 22/22 ok (17 canaries, 5 controls incl. the vacuity check) on 576ec08, clean tree; CI run 48643112362 green. M0 is archived to `docs/features/M0.json`. The PR is ready and waits on the owner's merge (human-owned paths); that merge confirms the M0 gate (D-006).
- What verification actually ran: `just canaries --report` (table in `docs/evidence/m0-012/verification.md`), `just web-lint-canaries` (21 cases), `just harness` (incl. `scripts/test_canaries.py`), `just test-integration && just coverage`, `./init.sh`.

## Changed This Session

- Code or behavior added: `scripts/canaries.py`, `just canaries`; ESLint `max-lines` / `max-lines-per-function` for web/ (+2 web lint canaries).
- Infrastructure or harness changes: first real grades in `docs/harness/quality-document.md`; `docs/dev/ci.md` -> Guardrail canaries.
- Decisions: D-012 (#40, which guardrails `just check` runs; default: current split) and D-013 (#41, accept ADR 0002/0003; default: build as if accepted) opened. `just canaries` is not in CI (~25 min, Docker).

## Broken Or Unverified

- Known defect: none.
- Risk for the next session:
  - PR #39 touches human-owned paths (`web/eslint.config.js`, `docs/harness/quality-document.md`), so the owner merges it. Until then `main` shows m0-012 `in_progress` and M0 unarchived; do not restart it, and do not treat #39 (ready, not a draft) as an idle PR to resume.
  - Not proven by a canary because the guardrail does not exist yet: performance gates (guardrail 7), SDK fixture compatibility (guardrail 4). The feature adding each must add its canary to `scripts/canaries.py`.
  - `just canaries` needs Docker (cloud sandbox: `dockerd &`, images from `mirror.gcr.io` tagged as in `compose.yaml`).

## Next Best Step

- Start M1: the lowest-priority `not_started` feature in `feature_list.json` whose `depends_on` are all `passing` (m0-012 counts as passing only once #39 is merged; until then, pick a feature that does not depend on it). Read D-012/D-013 answers first. Next ready feature: the lowest-priority `not_started` feature in `feature_list.json` whose `depends_on` are all `passing` (M1 starts with m1-001).
- What must not change: `docs/design.md`, the coverage floors, the lint limits, unless the owner approves.

## Commands

- Startup: `./init.sh` (install mise first: `curl -fsSL https://mise.run | sh`, then put `~/.local/bin` on PATH)
- Verification: `./scripts/verify.sh` (= `mise exec -- just check`)
- CI-only checks locally: `just contracts`, `just test-integration && just coverage origin/main`, `just security`, `just e2e`
- Guardrail canaries: `just canaries` (`--list`, `--only NAME`, `--report FILE`)
