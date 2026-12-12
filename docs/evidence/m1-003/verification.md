# m1-003 verification

Run on 2026-12-12 by the builder (`sk/awesome-euler-5t671u`).

| Step | Command / test | Result |
| --- | --- | --- |
| Rejects bad auth with 401 | `TestAuthentication` (`internal/ingest/intake`: no key, unknown key; a metastore failure is 503, not 401); `TestPostIngestEventsErrors/Unauthorized` (`internal/api/server`: 401, `WWW-Authenticate: Bearer`, cause hidden, response validated against `api/openapi.yaml`); `TestPostIngestEventsBearerToken`; integration: unknown and revoked keys in real PostgreSQL (`TestIngestTakesSimOutput`) | pass |
| Never fails a whole batch for one bad line | `TestOneBadLineNeverFailsTheBatch`, `TestEveryLineBadWritesNothing`, `TestLineEndingsAndEmptyLines`; integration: a mixed batch gives 2 accepted, lines 2 and 4 rejected | pass |
| Limits: 1,000 events / 1 MB, problem details | `TestRefusedBodies` (1,001 events; body over 1 MB raw, compressed, and after decompression; bad gzip; unknown encoding), `TestBatchAtTheLimits` (exactly 1,000 events and exactly 1 MB pass); `TestPostIngestEventsErrors` (413, 415, 400, 503 as `application/problem+json`, validated against the contract) | pass |
| Server receive time on every event | `TestOneBadLineNeverFailsTheBatch` (fixed clock, UTC), `TestDefaultClockIsNow`; integration: every written event has a receive time between request start and end, in UTC | pass |
| Integration test posts `gumption sim` output and asserts counts | `go test -tags integration -run TestIngestTakesSimOutput ./cmd/gumption/`: `gumption sim --url` (seed 7, 2 min at 20 runs/s, >1,000 events in several batches) against the serve wiring with keys in PostgreSQL 18; sim reports `ingest accepted N, rejected 0`; the writer got exactly the N events, in sim order, for the key's project | pass |
| `ts` year in UTC (owner note from m0-004) | `TestTimestampYearIsCheckedInUTC`: `9999-12-31T23:59:59-01:00` and `1970-01-01T00:00:00+23:59` rejected with field `ts`; `9999-12-31T23:59:59+01:00` accepted | pass |
| Mutation checks | UTC year check on the written year -> `TestTimestampYearIsCheckedInUTC` fails; event limit removed -> `TestRefusedBodies/too_many_events` fails; a bad line refuses the batch -> 4 tests fail | all caught |
| `just check` | `./scripts/verify.sh` (gen-check, lint, arch, test, web-check, contracts incl. oasdiff and docs-drift, secrets) | exit 0 |
| Integration and coverage | `just test-integration && just coverage origin/main` | exit 0; `internal/ingest` 97.6% (new), `internal/api` 96.6%, `cmd/gumption` 93.8%; no module dropped |
| e2e | `just e2e` (serve starts without PostgreSQL: lazy pool) | 6 passed |
