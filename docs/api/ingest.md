# Ingest API

SDKs and integrations send task events to one endpoint (docs/design.md →
Wire protocol). The contract is `POST /ingest/v1/events` in
[`api/openapi.yaml`](../../api/openapi.yaml); the events themselves follow
[event protocol v1](../protocol/event-v1.md).

## `POST /ingest/v1/events`

```bash
# A project's ingest key (created with the project; m1-002)
KEY=gik_...
printf '%s\n' "$EVENT1" "$EVENT2" | gzip | curl -sS \
  -H "Authorization: Bearer $KEY" \
  -H "Content-Encoding: gzip" \
  -H "Content-Type: application/x-ndjson" \
  --data-binary @- http://localhost:8080/ingest/v1/events
```

| Request | |
| --- | --- |
| `Authorization` | `Bearer <ingest key>`. The key names the project; the scheme is case-insensitive. Only `/ingest/v1` takes ingest keys, and they work nowhere else (security scheme `ingestKey`, `x-permission: ingest:write`). |
| `Content-Encoding` | `gzip` (what SDKs send), or `identity` / absent for plain NDJSON. Case-insensitive, and `x-gzip` means `gzip` (RFC 9110). Anything else is 415. |
| `Content-Type` | `application/x-ndjson`. The server does not check it. |
| Body | One event per line. `\n` or `\r\n` endings; the last line needs none. Lines of only whitespace are skipped: they are not events, but they keep their line number. |
| Limits | At most 1,000 events and 1 MB (1,048,576 bytes), both for the body as sent and for the NDJSON after decompression. |

### Answers

| Status | When | Body |
| --- | --- | --- |
| 202 | The batch was read. | `IngestResult` (below). |
| 400 | The body cannot be read, for example it is not valid gzip. | Problem details; `detail` says why. |
| 401 | The key is missing, unknown, revoked or expired. Also sets `WWW-Authenticate: Bearer`. | Problem details. |
| 413 | More than 1,000 events or more than 1 MB. Nothing is stored; split the batch and resend. | Problem details; `detail` says which limit. |
| 415 | `Content-Encoding` is neither `gzip` nor `identity`. | Problem details. |
| 503 | The key could not be checked (PostgreSQL unreachable) or the events could not be stored. Resend the batch later. | Problem details, without the internal cause. |

Every error is RFC 9457 problem details (`application/problem+json`;
[conventions](conventions.md#errors)).

### One bad event never fails the batch

Each line is checked on its own against protocol v1. Lines that pass are
stored; lines that fail are listed, in line order, with the 1-based line
number of the decompressed body, the field that broke a rule (absent when the
line as a whole is malformed, for example not JSON), and the rule:

```json
{"accepted": 998, "rejected": 2, "errors": [
  {"line": 17, "field": "attempt", "reason": "must be between 1 and 2147483647"},
  {"line": 403, "reason": "must be a JSON object"}]}
```

A rejected line will fail again if resent unchanged, so SDKs drop it (and
count it) rather than retry it. Only a 5xx answer or a network error is worth
a retry, and resending a whole batch is safe: events are idempotent by
`event_id`.

Beyond the JSON Schema, ingest refuses a `ts` that is outside the years
1970–9999 **in UTC**. The schema checks the year as written, so
`9999-12-31T23:59:59-01:00` passes it but is year 10000 in UTC, which no store
can hold; the line is rejected with field `ts`.

### Receive time

The server stamps every accepted event with its own receive time (UTC; one
time per batch). Comparing it with the event's `ts`, taken on the sender's
clock, measures clock skew (docs/design.md → Clock skew).

## Where the events go

`gumption serve` checks keys in PostgreSQL (`postgres.dsn`, connected on the
first request, so the server starts before the database is up). Until the
ClickHouse event store arrives (feature m1-004), `serve` accepts valid events
and **drops** them: the endpoint, its answers and its counts are final, but
nothing is stored yet.

## Implementation

| Part | Where |
| --- | --- |
| Handler (auth header, response mapping) | `internal/api/server/ingest.go` |
| Service port (`ingest.Service`, limits, errors) | `internal/ingest/port.go` |
| Intake (key check, gzip, line split, validation, receive time) | `internal/ingest/intake` |
| Where accepted events are written (`eventstore.EventWriter`) | `internal/eventstore/port.go` |

Try it with simulated traffic: `gumption sim --url=http://localhost:8080/ingest/v1/events --key=<key>`
([sim](../sim.md)) prints the accepted and rejected totals at the end.
