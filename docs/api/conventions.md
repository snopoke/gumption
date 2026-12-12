# API conventions

The public API's contract is [`api/openapi.yaml`](../../api/openapi.yaml)
(OpenAPI 3.1; human-owned, so a change needs the owner's review). This page
says what every operation in it follows (docs/design.md → API design), and
which test enforces each rule. The web UI uses only this API.

## Paths and versions

- Resource paths start with `/api/v1/`; ingest paths with `/ingest/v1/`
  (separate prefix and auth). A breaking change needs `/api/v2/`.
- Resources are nested under projects: `/api/v1/projects/{project}/...`;
  `{project}` (parameter `Project`) accepts the slug or the ID.
- Only the probes live at the root: `GET /healthz` and `GET /readyz`.

Test: `TestPathsUseVersionPrefix` (`internal/api/contract_test.go`).

## Authentication and `x-permission`

Every operation needs a browser session (`sessionCookie`) or a personal API
token (`bearerToken`, `Authorization: Bearer <token>`): the document's
top-level `security` says so, and an operation inherits it.

Every operation declares the permission it needs in `x-permission`:

- `public`: anyone may call it, without credentials. The operation must also
  set `security: []`. Public today: the probes, `GET /api/v1/auth/setup`,
  `POST /api/v1/auth/signup` and `POST /api/v1/auth/login`.
- `<resource>:<action>`, for example `runs:read` or `alert-rules:write`: the
  action `identity.Authorize` checks (docs/design.md → Access model). The
  actions are the constants in `internal/identity/port.go` (`identity.Actions`);
  today `session:read` and `session:delete`.

The server enforces this before any handler runs: `internal/api/server`
keeps a route table (one entry per operation: its `x-permission` and whether
it takes a JSON body) and authenticates and authorises every request that is
not `public`. Unsafe requests authenticated by the session cookie also need
the `X-CSRF-Token` header, and an operation with a JSON body refuses any other
content type with 415. Login, sessions and CSRF: [auth.md](auth.md).

Tests: `TestEveryOperationDeclaresPermission` (every operation has a valid
`x-permission`; `public` if and only if `security: []`),
`TestDefaultSecurityRequiresAuthentication`, `TestRoutesMatchContract` (the
route table equals the spec), `TestEveryPermissionIsAnAction` and
`TestEveryProtectedOperationRefusesAnonymous` (`internal/api/server`).

## Errors

Every 4xx, 5xx or `default` response is RFC 9457 problem details: content
type `application/problem+json`, schema `Problem` (`type`, `title`, `status`,
optional `detail` and `instance`) or an `allOf` that extends it with members
of its own (for example `ReadinessProblem` adds `checks`). `type` is
`about:blank` when the problem means no more than its status.

The server answers in the same format when no operation matches (404, 405,
with `Allow`), when a request cannot be decoded (400, with the reason in
`detail`), and when a handler fails (500, with no detail, since the error may
hold internals).

Tests: `TestErrorResponsesAreProblemDetails` (the contract) and
`TestUnknownRoutesAreProblemDetails`, `TestRequestErrorIsBadRequestWithDetail`,
`TestResponseErrorHidesTheError` (the server, `internal/api/server`).

## Lists, times and durations

- Lists use cursor pagination: query parameters `Cursor` (`cursor`, opaque)
  and `Limit` (`limit`, 1–500, default 50); the response carries `PageInfo`
  (`has_more`, and `next_cursor` when `has_more` is true).
- Timestamps (`Timestamp`) are ISO 8601 in UTC with a `Z` suffix.
- Durations (`DurationMs`) are integer milliseconds.
- Long-running list endpoints add Server-Sent Events (`Accept:
  text/event-stream`) when they arrive.

Test: `TestSharedConventionsExist` keeps these shared components.

## Probes

| Operation | Answers |
| --- | --- |
| `GET /healthz` | 200 `{"status":"ok"}` while the process serves HTTP. Checks nothing else. |
| `GET /readyz` | 200 `{"status":"ready","checks":[...]}` when every readiness check passes; 503 `ReadinessProblem` listing every check and why it failed otherwise. Each check has 2 s. |

Readiness checks implement `api.ReadinessCheck` (`internal/api/port.go`);
modules that own a dependency (PostgreSQL, ClickHouse) provide one and
`cmd/gumption` registers it. None is registered yet.

Run the server with `gumption serve` (`--listen`, default `:8080`):

```bash
go run ./cmd/gumption serve --listen 127.0.0.1:8080
curl -i localhost:8080/healthz
```

## Changing the contract

1. Edit `api/openapi.yaml` following this page.
2. `just gen` regenerates `internal/api/gen/` (oapi-codegen strict server,
   `std-http-server`; config `api/oapi-codegen.yaml`, version pinned by the
   `tool` directive in `go.mod`). Never edit generated files.
3. Implement the new methods of `gen.StrictServerInterface` in
   `internal/api/server`; the build fails until every operation has one, and
   `TestEveryOperationIsServed` checks the count.
4. `just check`. `just gen-check` fails if the committed generated code is not
   what `just gen` writes. The tests in `internal/api/server` check real
   responses against the contract with kin-openapi's validator.
5. Update the docs under `docs/api/` in the same PR: `just check` (`just
   docs-drift`, also in CI's `check` job) fails when `api/openapi.yaml` changes and no page
   under `docs/api/` does.
6. The PR touches `api/openapi.yaml`, so the owner reviews and merges it.

## Compatibility

Paths under a version prefix (`/api/vN/`, `/ingest/vN/`) promise backward
compatibility. `just check` (and so CI's `check` job) runs `just api-breaking`
(`scripts/api_breaking.py`): [oasdiff](https://github.com/oasdiff/oasdiff),
pinned in `mise.toml`, compares `api/openapi.yaml` with the PR's base commit
(the last release, once there is one) and fails on any breaking change of
severity `ERR` on a versioned path: a removed endpoint, a new required
parameter or request field, a removed response field, a narrower type, and so
on. The root probes are not versioned and not covered.

To make a breaking change, add the new shape under the next version prefix
(`/api/v2/...`) and keep the old one. oasdiff also lets two changes through,
both of which need the owner's review of the spec anyway:

- an operation marked `x-stability-level: draft` or `alpha` may change
  freely, so a new endpoint can be shaped before it is promised;
- an operation already marked `deprecated: true` at the base may be removed;
  if it also has an `x-sunset` date, not before that date. No minimum
  deprecation period is configured yet; one belongs with the first release.

oasdiff compares paths, not the document's `servers` list: changing
`servers[].url` (today `/`) moves every endpoint but passes the check, so the
owner's review of the spec has to catch it.

Run it locally with `just api-breaking` (base: the merge base with
`origin/main`) or `just api-breaking <ref>`.
