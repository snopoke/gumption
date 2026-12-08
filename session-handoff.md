# Session Handoff

## Verified Now

- What is currently working: m0-005 is `passing` (reviewer Accept in round 2) with its merge rules on `sk/dreamy-knuth-w9f6m8` (PR #27). `domain.Merge` is commutative, associative and idempotent with the zero `Run` as identity; `domain.MergeEvents` folds events into one run per (task_id, attempt). `just check` is green; `internal/domain` coverage 98.0%.
- What verification actually ran: the five m0-005 verification steps (pointers in its `evidence`) and about 30 mutations of `run.go`/`run_compare.go`, each caught.

## Changed This Session

- Code or behavior added: `internal/domain/run.go`, `run_compare.go`, `run_test.go`, `run_property_test.go`; `docs/concepts/runs-and-merge-rules.md`.
- Infrastructure or harness changes: none. Session 007 moved to `docs/progress/2026-12.md`.
- Decisions: in the Session 012 entry of `claude-progress.md` and the concept page. Notably, a run's tags come from one event (the earliest with tags), not a union. No new human question. D-011 (#22) still has no answer.

## Broken Or Unverified

- Known defect: none.
- Unverified path: nothing consumes `Run` yet; the ClickHouse `task_runs` view does not exist.
- Risk for the next session:
  - The eventstore feature must reproduce the same rules in ClickHouse, including the value tie-breaks for a reused event ID; test it against `domain.MergeEvents`.
  - Tags added by the worker after enqueue are dropped when the enqueue event had tags. Revisit with pilot data.
  - The `ts` year range (1970–9999) applies to the written year, not to UTC. m1-003 (intake) must reject or clamp out-of-range UTC years; see its `notes`.
  - `TestSchemaAndDomainAgreeOnHugeExponents` adds about 9 s to `just check`. Moving it out needs the owner.

## Next Best Step

- If PR #27 is still open: Accept is recorded in its description; merge it once CI is green (agent-owned, no `human_gate`).
- Then the lowest `priority` `not_started` feature in `feature_list.json` whose dependencies are `passing`.
- What must not change: `docs/design.md` and the lint limits, unless the owner approves.

## Commands

- Startup: `./init.sh` (install mise first: `curl -fsSL https://mise.run | sh`, then put `~/.local/bin` on PATH)
- Verification: `./scripts/verify.sh` (= `mise exec -- just check`)
- Focused debug command: `go test -count=1 -cover -run 'Merge|Derived|RunState|RunFrom' ./internal/domain/`
