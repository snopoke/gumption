# API conventions

The HTTP API is defined by [`api/openapi.yaml`](../../api/openapi.yaml)
(OpenAPI 3.1, human-owned). The server, and from m0-007 the web client, are
generated from it, so neither can drift from the contract. Design background:
`docs/design.md` → API design.

## Rules every operation follows

| Rule | Checked by |
| --- | --- |
| Paths start with `/api/v1/`. Only the operational `/healthz` and `/readyz` are unversioned. A breaking change needs `/api/v2`. | `internal/api/contract_test.go` |
| Every operation has a unique `operationId`. | `contract_test.go` |
| Every operation has `x-permission`: `public` (no authentication) or `<resource>:<action>`, for example `runs:read`. | `contract_test.go` |
| Errors are RFC 9457 problem details, `application/problem+json`: every operation's `default` response is `$ref: "#/components/responses/Problem"`. | `contract_test.go`; the router's own 404 and 405 answers too (`internal/api/httpapi`) |
| Lists use cursor pagination: parameters `#/components/parameters/Cursor` and `Limit`, and a response object with `items` plus the `PageInfo` fields (`next_cursor`, null on the last page). | review (no list endpoint yet) |
| Timestamps are ISO 8601 in UTC (`format: date-time`); durations are integer milliseconds named `*_ms`. | review |

### Problem details

```json
{"type":"about:blank","title":"Service Unavailable","status":503,
 "detail":"one or more dependencies are not ready",
 "errors":[{"pointer":"clickhouse","detail":"not ready"}]}
```

`title` is the HTTP status text; `detail` explains this occurrence; `errors`
lists per-field or per-check causes (`pointer` is a JSON Pointer into the
request body, or the name of a parameter or check). A 500 never carries the
internal cause: it is logged instead.

## Operational endpoints

| Endpoint | Meaning |
| --- | --- |
| `GET /healthz` | 200 `{"status":"ok"}` while the process serves HTTP. Checks nothing else. |
| `GET /readyz` | 200 when every registered readiness check passes; otherwise 503 with a problem naming each failing check. Checks are `api.ReadinessCheck` values passed by `cmd/gumption` (none yet; the store features add theirs). All checks of one request share a 5 s timeout. |

## Adding or changing an endpoint

1. Change `api/openapi.yaml` first (the PR then needs the owner's review:
   it is in `.github/CODEOWNERS`).
2. Run `just gen`. Never edit `internal/api/gen/`.
3. Implement the new method of `gen.StrictServerInterface` in
   `internal/api/httpapi`, calling service ports only.
4. `just check`: `gen-check` fails if the generated code is stale,
   `contract_test.go` if a convention is broken, `go build` if a generated
   method is not implemented.
