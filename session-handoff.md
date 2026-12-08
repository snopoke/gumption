# Session Handoff

## Verified Now

- What is currently working: m0-004 is `passing` on `sk/eloquent-goodall-hu586n` (PR #25, reviewer Accept in round 3, ready; the owner merges because it touches `/schema/`). `schema/event.v1.json` is the wire contract; `domain.ParseEvent`/`domain.Validate` apply the same rules; `internal/ingest/schema_agreement_test.go` checks both on every fixture in `schema/fixtures/` and on 24,021 mutations. `just check` is green.
- What verification actually ran: the three m0-004 verification steps, three deliberate drifts that each failed the agreement test, a Python `jsonschema` cross-check of the fixtures (not in CI). Pointers in the m0-004 `evidence`.

## Changed This Session

- Code or behavior added: `internal/domain/{event,decode,validate,number}.go` and tests, the agreement test in `internal/ingest`, `docs/protocol/event-v1.md`.
- Infrastructure or harness changes: `schema/` (human-owned) created. New test dependency `github.com/santhosh-tekuri/jsonschema/v6` (used only in `internal/ingest` tests). Session 005 moved to `docs/progress/2026-11.md`.
- Decisions: the contract choices are listed in the Session 010 entry of `claude-progress.md` and in the PR description. No new human question. D-011 (#22) still has no answer.

## Broken Or Unverified

- Known defect: none.
- Unverified path: none for this feature. Ingest intake does not exist yet, so no HTTP path uses `ParseEvent`.
- Risk for the next session:
  - PR #25 touches `/schema/`: the owner merges it. If it is still open, check it for review comments first; any change the owner asks for in a rule goes into the schema, a fixture and the domain code together.
  - Open on PR #25 for the owner: the `ts` year range (1970–9999) applies to the written year, not UTC; `9999-12-31T23:59:59-01:00` is accepted but cannot be JSON-marshalled in UTC. Suggested fix: written years 1971–9998 in the schema pattern and `tsPattern`, plus fixtures.
  - A change to an event rule must change `schema/event.v1.json`, `schema/fixtures/` and `internal/domain` together; the agreement test fails otherwise.
  - The ingest intake feature must keep `schema_agreement_test.go` in `internal/ingest`.
  - `TestSchemaAndDomainAgreeOnHugeExponents` adds ~9 s to `just check`. Moving it to a slower target changes what `just check` runs, so it needs the owner.
  - The go-arch-lint deep-scan risk from m0-014 still holds until m0-015: keep one untagged file in each package.

## Next Best Step

- Highest-priority unfinished feature: m0-015 "Arch check for packages whose files are all behind build constraints" (priority 5, ready). It changes `.go-arch-lint.yml` (human-owned).
- Why it is next: lowest priority number that is ready once m0-004 is done.
- What counts as passing: the feature's `verification` steps in `feature_list.json`.
- What must not change during that step: `docs/design.md` and the lint limits, unless the owner approves.

## Commands

- Startup: `./init.sh` (install mise first: `curl -fsSL https://mise.run | sh`, then put `~/.local/bin` on PATH)
- Verification: `./scripts/verify.sh` (= `mise exec -- just check`)
- Focused debug command: `mise exec -- go test ./internal/domain/ ./internal/ingest/ -run 'Agree|ParseEvent|Validate' -v`
