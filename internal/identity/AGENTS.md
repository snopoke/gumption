# identity

## Purpose
Owns: Users, sessions, invites, API tokens, project membership, authorisation checks (docs/design.md → Modules and boundaries).

Status: bootstrap auth (m1-008). `port.go` has the `Service` interface (sign-up
of the first user, login, logout, session authentication), `Principal`,
`Action` and `Actions()`, and `Authorize`, the only authorisation check.
`local/` is the built-in `Service`: argon2id passwords and browser sessions
kept in the metastore (`metastore.UserStore`, `metastore.SessionStore`).
Invites, project roles and API tokens come with m3-007. User docs:
`docs/api/auth.md`.

## Public interface
`port.go`, package `github.com/snopoke/gumption/internal/identity`: authentication and the authorisation checks the `api` calls for every operation.

The root package is the port. Implementations (adapters, built-in plugins,
generated code) go in subpackages of `internal/identity/`, which only this module
and `cmd/gumption` may import (ADR 0002).

## Invariants
- Every API operation declares a permission (design → Mechanical guardrails 8),
  and it is one of `Actions()` (`TestEveryPermissionIsAnAction` in
  `internal/api/server`).
- `Authorize` is the only role check: no non-test Go file outside this module
  reads `InstanceAdmin` or `Role` in a condition, or constructs a `Principal`
  (`SessionPrincipal`). `TestAuthorizeIsTheOnlyCheck` walks the repository;
  `TestRoleViolationsCatches` is its canary. `Principal`'s fields are
  unexported for the same reason.
- Unknown actions are denied to everyone but instance admins; anonymous
  principals get `ErrUnauthenticated` for anything not `public`
  (`TestAuthorize`).
- Passwords are argon2id (OWASP minimum: m=19456 KiB, t=2, p=1), PHC strings,
  verified with the parameters stored in the hash; parameters in a stored
  hash are bounded (1 GiB, 16 iterations) so a planted row cannot exhaust the
  server (`TestDefaultParams`, `TestParseHashRejectsMalformed`). At most 4
  hashes run at once (`TestHashingWaitsForASlot`).
- A wrong email costs one argon2id verification, like a wrong password
  (`TestLogInSpendsAHashOnUnknownEmails`), and both are the same
  `ErrUnauthenticated`.
- Session tokens are 256 random bits (base64url, 43 characters); only their
  SHA-256 is stored, and a malformed token is refused without a query. The
  CSRF token is HMAC-SHA256(token, "gumption csrf v1"), compared in constant
  time (`TestCSRFTokenIsBoundToTheSession`, `TestCheckCSRF`).
- Sessions last `DefaultSessionTTL` (14 days) from login and do not slide.

## Allowed imports
Design cell: `platform`, `domain`, `metastore` port.

Enforced by `.go-arch-lint.yml` (components `identity` and `identity-impl`):
- `internal/identity` (the port) may import: `internal/platform`, `internal/domain`, `internal/metastore`; and itself, from an external test package (`identity_test`).
- `internal/identity/...` (implementations) may import any package of this module plus the same list.
- Third-party modules: allowed in the port and in implementations.

Changing this list changes `docs/design.md` and `.go-arch-lint.yml`, both
human-owned: propose an ADR, never work around the rule.

## How to test
- Unit: `go test ./internal/identity/...` (`local` uses an in-memory store and
  cheap argon2id parameters; `TestDefaultParams` runs the real ones)
- Through PostgreSQL and HTTP: `go test -tags integration -run TestBootstrapAuth ./cmd/gumption/`
- Import rules: `just arch` (and `just arch-canaries` for the rules themselves)
- Coverage floor: 90%

## Gotchas
- This whole directory is human-owned (`.github/CODEOWNERS`): every PR that touches it needs the owner's approval.
- `identity.Session` (a started session with its secret token) is not
  `metastore.Session` (a stored row, hash only).
- Normalise emails with `local.NormalizeEmail` before any store lookup; the
  store compares exactly, and the schema rejects upper case.
