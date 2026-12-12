# m1-002 verification (and D-012 canaries)

Run on 2026-12-11 by the builder (`sk/awesome-euler-gd5xs6`, PR #43).

## m1-002

| Step | Command / test | Result |
| --- | --- | --- |
| Migration adds `projects` and `ingest_keys` (hashed) | `schema/postgres/00002_projects_ingest_keys.sql`; `TestIngestKeyStoredHashed`, `TestProjectConstraintsInSchema` | pass |
| sqlc queries + metastore adapter with integration tests | `go test -tags integration -count=1 ./internal/metastore/...` (`TestProjects`, `TestIngestKeyCreateAndAuthenticate`, `TestIngestKeyRevoke`, `TestStoreReportsDatabaseErrors`); `just gen-check` | pass |
| Ingest key rotation with an overlap window | `TestIngestKeyRotationOverlap`, `TestIngestKeyRotationEdges`, `TestRotationLocksTheKeyRow` | pass |
| Mutation check | the `expires_at` condition removed from `ActiveIngestKeyByHash` (generated file, edited temporarily and restored) | both rotation tests fail |
| Mutation check (review round 1) | `FOR UPDATE` removed from `IngestKeyForUpdate`; `go test -tags integration -count=3 -run TestRotationLocksTheKeyRow` | fails 3/3 (rotation succeeds on a key revoked while it waited) |
| Coverage | `just test-integration && just coverage origin/main` | `internal/metastore` 88.5% (79.6% at the base); all floors met |
| CI | run 48848649867 on 8a09089; run 48854643654 on e384a2a (round 1 fixes); run 48856076515 on 375e4ea (round 2 fixes, reviewed: Accept) | check, integration, e2e, security, verify green |
| Project scoping (round 2) | `TestIngestKeyCrossProject`; mutation: `project_id` condition dropped from both queries | fails |

## D-012: contract and secrets canaries through `just check`

`python3 scripts/canaries.py --only docs-drift,oasdiff,secrets,go-lint` on a
clean tree:

Canary run on `8a0908953a97` (2026-12-11 18:43 UTC).

| Canary | Gate | Result | Detail | Seconds |
| --- | --- | --- | --- | --- |
| control: check | `BASE_SHA=<base> just check` | ok | passes unmodified | 168 |
| go-lint | `BASE_SHA=<base> just check` | ok | `lint` failed with /errcheck/ | 28 |
| docs-drift | `BASE_SHA=<base> just check` | ok | `docs-drift` failed with /api/openapi\.yaml \(API contract\) changed, but docs/api/\* did not/ | 148 |
| oasdiff | `BASE_SHA=<base> just check` | ok | `api-breaking` failed with /api-path-removed-without-deprecation[^\n]*\n\s*in API GET /api/v1/zz-canaries/ | 151 |
| secrets | `BASE_SHA=<base> just check` | ok | `secrets` failed with /leaks found: [1-9]/ | 153 |
