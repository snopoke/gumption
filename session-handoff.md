# Session Handoff

## Verified Now

- What is currently working: m0-015 is `passing` on `sk/funny-bohr-pzype5` (PR #26, reviewer Accept in round 3, ready; the owner merges per its `human_gate`). `just arch` runs `scripts/arch.py`, so go-arch-lint's deep scan checks a package whose files are all behind build tags or another GOOS instead of aborting. It also deep-scans every non-test file behind constraints under a configuration that loads it. `just check` is green, and CI `verify` is green on 578ac33.
- What verification actually ran: the three m0-015 verification steps and six mutations of `scripts/arch.py`, each caught by `just arch-canaries`. Pointers are in the m0-015 `evidence`.

## Changed This Session

- Code or behavior added: `scripts/arch.py`, `scripts/test_arch.py`, and `CONSTRAINT_CASES` in `scripts/arch_canaries.py`. The `just arch` recipe now runs the script. README updated.
- Infrastructure or harness changes: none in human-owned paths; `.go-arch-lint.yml` is unchanged. Session 006 moved to `docs/progress/2026-12.md`.
- Decisions: listed in the Session 011 entry of `claude-progress.md`. No new human question. D-011 (#22) still has no answer.

## Broken Or Unverified

- Known defect: none.
- Unverified path: nothing in the repo is behind build constraints yet, so on `main` the extra runs only happen in the canaries.
- Risk for the next session:
  - PR #26: the feature's `human_gate` leaves the merge to the owner. If the PR is still open, check it for review comments first.
  - An extra-configuration run deep-scans every package that loads there. A package that does not type-check under, say, GOOS=windows fails `just arch` once any `_windows.go` file exists. A nested module that holds only tagged files fails with go-arch-lint's raw error.
  - The `ts` year range (1970–9999) applies to the written year, not to UTC. m1-003 (intake) must reject or clamp out-of-range UTC years; see its `notes`.
  - Any change to an event rule must change `schema/event.v1.json`, `schema/fixtures/` and `internal/domain` together.
  - `TestSchemaAndDomainAgreeOnHugeExponents` adds about 9 s to `just check`. Moving it out needs the owner.

## Next Best Step

- Highest-priority unfinished feature: the lowest `priority` `not_started` feature in `feature_list.json` whose dependencies are `passing`, once PR #26 merges.
- What must not change: `docs/design.md` and the lint limits, unless the owner approves.

## Commands

- Startup: `./init.sh` (install mise first: `curl -fsSL https://mise.run | sh`, then put `~/.local/bin` on PATH)
- Verification: `./scripts/verify.sh` (= `mise exec -- just check`)
- Focused debug command: `mise exec -- python3 scripts/arch.py` and `mise exec -- python3 scripts/arch_canaries.py`
