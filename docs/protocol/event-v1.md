# Event protocol v1

The wire format every SDK sends to `POST /ingest/v1/events`: gzip-compressed
NDJSON, one event per line (docs/design.md → Wire protocol). The contract is
the JSON Schema [`schema/event.v1.json`](../../schema/event.v1.json); the
server applies the same rules in Go (`internal/domain`, `ParseEvent` and
`Validate`). [`schema/fixtures/`](../../schema/fixtures/) holds the cases both
must agree on, and a test fails if they ever disagree. The endpoint, its
limits and its answers are in the [ingest API](../api/ingest.md).

## An event

```json
{"v":1,"event_id":"0193f0c2-6b1e-7a3c-9f00-5d2b8c4e1a77","type":"failed",
 "ts":"2026-11-25T18:04:11.532Z","task_id":"b7e1c9d2-4f3a-4e8b-9c1d-2a3b4c5d6e7f",
 "attempt":2,"task_name":"apps.chat.tasks.send_message","queue":"chat","env":"prod",
 "worker_id":"celery@ip-10-0-3-12:4711","duration_ms":8412,
 "tags":{"tenant":"acme","team_id":"42"},
 "error":{"type":"httpx.ReadTimeout","message":"timed out",
          "stack":[{"filename":"apps/chat/tasks.py","function":"send_message",
                    "module":"apps.chat.tasks","lineno":88,"in_app":true}],
          "fingerprint":null}}
```

## Fields

| Field | Required | Rule |
| --- | --- | --- |
| `v` | yes | `1` |
| `event_id` | yes | UUIDv7, 8-4-4-4-12 hex, either case. Generate one per event; resend the same ID on retry. |
| `type` | yes | `enqueued`, `started`, `heartbeat`, `succeeded`, `failed`, `retried`, `revoked`, `rejected` |
| `ts` | yes | RFC 3339 with an offset (`Z` or `±hh:mm`), upper-case `T`, up to 9 fraction digits, years 1970–9999, a real calendar date, no leap second |
| `task_id` | yes | 1–255 characters |
| `attempt` | yes | integer 1–2,147,483,647; a retry opens attempt + 1 |
| `task_name` | yes | 1–255 characters |
| `queue`, `env` | no | 1–255 characters |
| `worker_id` | on `started`, `heartbeat` | 1–255 characters |
| `duration_ms` | no | integer 0–2^53−1, from the worker's monotonic clock |
| `tags` | no | object of string values: at most 32 keys, keys 1–64 characters, values at most 200 |
| `error` | on `failed`; allowed on `retried`, `rejected` only | see below |

`error`: `type` (required, 1–255 characters), `message` (at most 8,192),
`stack` (at most 50 frames, innermost last), `fingerprint` (1–128 characters,
or null for "server computes it"). A frame has optional `filename` (512),
`function` (256), `module` (256), `lineno` (integer 0–2,147,483,647),
`context_line` (256) and `in_app` (boolean); so a full stack carries at most
64,000 characters of frame text: the design's 64 KB budget, counted in
characters (code points) like every other limit, so up to 4 bytes each.

General rules:

- Lengths count Unicode code points, not bytes.
- An integer may be written in any JSON form without a fraction: `2`, `2.0`
  and `2e0` are the same. A number is rejected, even when its value is an
  integer, if its exponent is outside the 64-bit range
  (`0e99999999999999999999`) or, for a non-zero number, its exponent less
  its fraction digits is beyond ±1,000,000. The Go JSON Schema validator the
  server is tested against cannot read such numbers; other validators may
  accept them. SDKs never need one.
- `null` is never a valid value of a named field, except
  `error.fingerprint`.
- Fields the schema does not name are ignored, so a newer SDK can add an
  optional field without being rejected by an older server.
- Tag limits apply per event. A run takes its tags from one event (the
  earliest that has tags), so it keeps the same limits
  (`docs/concepts/runs-and-merge-rules.md`).

## Writing an SDK

Truncate before sending: messages to 8,192 characters, stacks to the 50
innermost frames, frame strings to their limits. The server rejects an event
that breaks a rule (and accepts the rest of its batch) rather than
truncating it. Validate your SDK's output against `schema/event.v1.json` with
date-time format assertion on; a validator that treats `format` as an
annotation only still checks the `ts` pattern, but not that the date exists.
