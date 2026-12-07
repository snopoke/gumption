# Event protocol v1 fixtures

One event per file, checked against `schema/event.v1.json` and against
`domain.ParseEvent` by `internal/ingest/schema_agreement_test.go`; both must
give every file the verdict of its directory.

- `valid/<case>.json`: accepted by both.
- `invalid/<field>--<reason>.json`: rejected by both. `<field>` is the field
  `domain.ParseEvent` must blame (`event` for the line as a whole); a nested
  path such as `error.stack` also matches errors below it
  (`error.stack[1].filename`). `internal/domain/fixtures_test.go` checks it.

A file may span several lines; the ingest endpoint receives each event as one
NDJSON line. Add a fixture for every rule you add or change in the schema.
