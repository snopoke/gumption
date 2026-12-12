# ingest

## Purpose
Owns: HTTP intake, ingest-key auth, decoding, validation, batching, write to `EventSink` (docs/design.md → Modules and boundaries).

Status: batch intake (m1-003). `POST /ingest/v1/events` works end to end
(docs/api/ingest.md); `EventSink` (probes) and queue samples come later.

## Public interface
`port.go`, package `github.com/snopoke/gumption/internal/ingest`: `Service` (`IngestBatch(ctx, Batch) (Result, error)`), the service the `api` mounts; `Batch`, `Result`, `LineError`; the limits `MaxBatchEvents` (1,000) and `MaxBatchBytes` (1 MB); the errors that refuse a whole batch (`ErrUnauthorized`, `ErrUnsupportedEncoding`, `ErrMalformed`, `ErrTooLarge`, `ErrUnavailable`). Later: the `EventSink` that other modules (`probes`) write samples to.

Packages:
- `internal/ingest/intake`: `intake.New(keys, writer)` implements `Service`: authenticates the key (`KeyAuthenticator`, which `metastore.IngestKeyStore` satisfies), reads at most 1 MB before and after gzip, splits lines, checks each with `domain.ParseEvent` plus the UTC year of `ts`, and writes the accepted events, stamped with one receive time, in one `eventstore.EventWriter.WriteEvents` call.

The root package is the port. Implementations (adapters, built-in plugins,
generated code) go in subpackages of `internal/ingest/`, which only this module
and `cmd/gumption` may import (ADR 0002).

## Invariants
- One bad event never fails a whole batch (design → Wire protocol): `TestOneBadLineNeverFailsTheBatch`, `TestEveryLineBadWritesNothing` (`intake`), and the integration test `TestIngestTakesSimOutput` (`cmd/gumption`).
- A refused batch (any `Err*`) writes nothing: `TestRefusedBodies`, `TestAuthentication`.
- The limits hold before and after decompression, and exactly at the limit a batch passes: `TestRefusedBodies`, `TestBatchAtTheLimits`.
- Every accepted event carries the server's receive time in UTC and the key's project: `TestOneBadLineNeverFailsTheBatch`, `TestDefaultClockIsNow`.
- `ts` must be in years 1970-9999 in UTC, not just as written (owner, m0-004): `TestTimestampYearIsCheckedInUTC`.
- A metastore or writer failure is `ErrUnavailable` (503, retry), never `ErrUnauthorized` (the client would give up on a good key): `TestAuthentication`, `TestWriteFailureIsUnavailable`.
- The wire contract and the validator ingest will call agree: `schema_agreement_test.go` checks `schema/event.v1.json` (via `github.com/santhosh-tekuri/jsonschema/v6`, date-time assertion on) and `domain.ParseEvent` on every fixture in `schema/fixtures/` and on about 24,000 single-field mutations of the small valid fixtures (`TestSchemaAndDomainAgreeOnHugeExponents` adds the ~1 MB numbers at the validator's exponent limit).

## Allowed imports
Design cell: `platform`, `domain`, `eventstore` port, `metastore` port.

Enforced by `.go-arch-lint.yml` (components `ingest` and `ingest-impl`):
- `internal/ingest` (the port) may import: `internal/platform`, `internal/domain`, `internal/eventstore`, `internal/metastore`; and itself, from an external test package (`ingest_test`).
- `internal/ingest/...` (implementations) may import any package of this module plus the same list.
- Third-party modules: allowed in the port and in implementations.

Changing this list changes `docs/design.md` and `.go-arch-lint.yml`, both
human-owned: propose an ADR, never work around the rule.

## How to test
- Unit: `go test ./internal/ingest/...`
- Import rules: `just arch` (and `just arch-canaries` for the rules themselves)
- Coverage floor: 70%

## Gotchas
- `intake` must not import `metastore/postgres` or any other adapter (ADR 0002): it takes a `KeyAuthenticator` and an `eventstore.EventWriter`, and `cmd/gumption` passes the adapters. The integration test with real PostgreSQL lives in `cmd/gumption` for the same reason.
- Until m1-004, `gumption serve` writes to `droppedEvents` (`cmd/gumption/serve.go`): valid events are counted and dropped.
- `schema_agreement_test.go` tests a domain rule from here because domain may not import third-party modules (m0-004). Keep it here when the intake code arrives.
- Plugins for this port (`plugins/<port>/<name>/`) declare their configuration struct in `config.go` or `config_*.go` of their package. The docs-drift check (`scripts/docs_drift.py`, docs/dev/ci.md -> Contract checks) pairs only those files with `docs/plugins/<port>/<name>.md`; a struct elsewhere escapes it.
