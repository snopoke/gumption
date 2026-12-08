# domain

## Purpose
Owns: Event, run, and query types; merge rules; validation. Pure code, no I/O (docs/design.md → Modules and boundaries).

Status: event types and validation (m0-004); run types and merge rules
(m0-005). Query types arrive with later features.

## Public interface
`port.go`, package `github.com/snopoke/gumption/internal/domain`: the event, run and query types shared by every module, the merge rules that fold events into runs, and validation.

- `event.go`: `Event`, `EventType` (the eight types), `ErrorInfo`, `Frame`, `ValidationError`, and the protocol v1 limits as constants.
- `decode.go`: `ParseEvent(line)` decodes one NDJSON line strictly (JSON types, required fields, null) and then calls `Validate`.
- `validate.go`: `Validate(Event)` applies the value rules (lengths, ranges, event ID format, per-type required and forbidden fields).
- `number.go`: integers in any JSON spelling (`2.0`, `2e0`), without big-number arithmetic.
- `run.go`: `Run`, `RunKey`, `RunState` (with derived `stale` and `lost`), `RunStateOf`, `RunFromEvent`, `Merge`, `MergeEvents`. `run_compare.go`: tie-break orders. Rules: `docs/concepts/runs-and-merge-rules.md`.

The root package is the port. Implementations (adapters, built-in plugins,
generated code) go in subpackages of `internal/domain/`, which only this module
and `cmd/gumption` may import (ADR 0002).

## Invariants
- Pure code: no I/O, no third-party modules. Enforced by `.go-arch-lint.yml` (no vendor imports).
- Merge rules stay commutative, associative and idempotent, with the zero `Run` as identity: `run_property_test.go` (`TestMergeIs*`, `TestMergeEventsIgnoresOrderAndDuplicates`, `TestMergeOfPartsEqualsMergeOfWhole`, `TestMergeEventsFollowsTheRules`). Every `Run` field must be a min or max over a total order. A counter would break idempotence; a tag union would need a deterministic winner per key and a 32-key cap.
- No event sets `stale` or `lost` (`TestDerivedStatesAreNotSettableByEvents`).
- `ParseEvent` accepts exactly the lines `schema/event.v1.json` accepts: `internal/ingest/schema_agreement_test.go` (`TestSchemaAndDomainAgreeOnFixtures`, `TestSchemaAndDomainAgreeOnMutations`), and `fixtures_test.go` checks which field each invalid fixture blames.

## Allowed imports
Design cell: `platform`.

Enforced by `.go-arch-lint.yml` (components `domain` and `domain-impl`):
- `internal/domain` (the port) may import: `internal/platform`; and itself, from an external test package (`domain_test`).
- `internal/domain/...` (implementations) may import any package of this module plus the same list.
- Third-party modules: none, in the port or in implementations.

Changing this list changes `docs/design.md` and `.go-arch-lint.yml`, both
human-owned: propose an ADR, never work around the rule.

## How to test
- Unit: `go test ./internal/domain/...`
- Import rules: `just arch` (and `just arch-canaries` for the rules themselves)
- Coverage floor: 90%

## Gotchas
- `internal/domain/query*.go` (MetricQuery definitions) is a human-owned contract (`.github/CODEOWNERS`).
- A change to an event rule is a contract change: edit `schema/event.v1.json` (human-owned) first, add fixtures under `schema/fixtures/`, then change `validate.go` or `decode.go`. The limits in `event.go` and the schema must name the same numbers.
- The JSON Schema test cannot live here: it needs a third-party validator and domain may import none, tests included. It lives in `internal/ingest`.
- `Frame.Lineno` 0 and `Frame.InApp` false also mean absent. The fingerprint feature (top in-app frame) may need to tell them apart; make them pointers then.
- `parseInteger` rejects exactly the numbers `math/big.Rat.SetString` (used by the Go schema validator) cannot read: an exponent outside int64, or, for a non-zero number, an exponent less fraction digits beyond ±1,000,000. `TestParseEventIntegerSpellings` and `TestSchemaAndDomainAgreeOnHugeExponents` hold the edge cases.
- A new `Run` field needs a rule in `Merge`, a check in `checkRules`/`checkDescriptors` (the oracle in `run_property_test.go`), and a row in `docs/concepts/runs-and-merge-rules.md`. Values that tie on timestamp and event ID must be ordered by value (`run_compare.go`), or commutativity breaks for a reused event ID; add the field to `fieldFlips` in `run_test.go` (`TestMergeOrdersReusedIDsByContent`).
- `RunFromEvent` converts times to UTC and lower-cases event IDs; without that, the same instant in two offsets breaks commutativity (a mutation test showed it).
- An optional string field's zero value means absent, so `ParseEvent` rejects `""` for `queue`, `env`, `worker_id` and `error.fingerprint` before `Validate` sees it.
