# Authentication: sign-up, login and sessions

Feature m1-008. Design: docs/design.md → Access model, → Authentication and
credentials.

## The first user

A new install has no users. `GET /api/v1/auth/setup` answers
`{"signup_open": true}` until the first user exists, and the UI sends the
first visitor to the sign-up page.

`POST /api/v1/auth/signup` with `{"email", "name", "password"}` creates that
user as **instance admin** and logs them in (201, with the session cookie).
After that, sign-up is closed: the same request answers 403, and new users
join by invite (m3-007). Two concurrent sign-ups on an empty install create
one user; the other gets 403.

Rules: the email is trimmed and lowercased (one account per address,
whatever the case) and must look like `name@example.com` (at most 254
characters); the name has 1-200 characters; the password 12-256 characters.
A broken rule answers 400 with the rule in `detail`.

## Login and logout

`POST /api/v1/auth/login` with `{"email", "password"}` answers 200 with the
session and sets the cookie. A wrong email and a wrong password get the same
401 (`wrong email or password`), and take the same time: an unknown email is
checked against a dummy hash.

`GET /api/v1/auth/session` returns the logged-in user, when the session
expires, and its CSRF token. `DELETE /api/v1/auth/session` (with the CSRF
header) ends the session on the server and clears the cookie (204).

```sh
curl -c jar -H 'Content-Type: application/json' \
  -d '{"email":"ada@example.com","password":"correct horse battery"}' \
  http://localhost:8080/api/v1/auth/login
# -> {"user":{...},"expires_at":"...","csrf_token":"<token>"}
curl -b jar http://localhost:8080/api/v1/auth/session
curl -b jar -X DELETE -H 'X-CSRF-Token: <token>' http://localhost:8080/api/v1/auth/session
```

Scripts should use personal API tokens (`Authorization: Bearer`, m3-007)
rather than sessions; until they exist, every operation that is not public
needs a session.

## The session cookie

| Attribute | Value | Why |
| --- | --- | --- |
| Name | `gumption_session` | `api/openapi.yaml` → `sessionCookie` |
| Value | 256 random bits, base64url | the server stores only its SHA-256 (`sessions.token_hash`) |
| `HttpOnly` | always | page scripts cannot read it |
| `SameSite` | `Lax` | other sites' requests do not carry it, except top-level navigations |
| `Secure` | when the request came over HTTPS (TLS, or `X-Forwarded-Proto: https` from a proxy) | an install served over plain HTTP still works; serve it over HTTPS in production |
| `Path` | `/` | |
| Lifetime | 14 days from login (`Max-Age`, `Expires`); it does not slide | a stolen cookie stops working within that time |

Logging out deletes the session row, so a copied cookie stops working at
once. Deleting a user deletes their sessions.

## CSRF protection

Every POST, PUT, PATCH or DELETE authenticated by the session cookie must
send the session's CSRF token in the `X-CSRF-Token` header, or it is
refused with 403 before the handler runs. The token comes back from login,
sign-up and `GET /api/v1/auth/session`; the web UI's API client sends it
automatically.

The token is an HMAC-SHA256 of the session's secret (the OWASP "HMAC-based
token" pattern): only a holder of the cookie's value can compute it, it is
bound to that one session, and a page on another site cannot read it from a
response. Login and sign-up have no session yet; they accept only
`Content-Type: application/json` (415 otherwise), which a cross-site HTML
form cannot send without a CORS preflight, which the server does not grant.

## Passwords

Passwords are hashed with **argon2id** (RFC 9106) at OWASP's minimum
parameters: 19 MiB, 2 iterations, 1 lane, 16-byte random salt, 32-byte key,
stored as a PHC string (`$argon2id$v=19$m=19456,t=2,p=1$<salt>$<hash>`).
Verification reads the parameters from the stored hash, so the cost can be
raised later without invalidating passwords. At most 4 hashes run at once,
so a burst of logins cannot exhaust the server's memory.

## Authorisation

Every operation declares a permission (`x-permission`, see
[conventions.md](conventions.md)). The server authenticates the request,
then calls `identity.Authorize(principal, action, project)`, the only
authorisation check in the code base (`TestAuthorizeIsTheOnlyCheck` fails
if any other package reads a role in a condition). Today:

- `public` needs nothing;
- `session:read`, `session:delete` (your own session) need any logged-in user;
- every other action needs an instance admin, until project roles arrive
  with invites (m3-007).

## Errors

| Status | When |
| --- | --- |
| 400 | a field breaks a rule, or the body is not valid JSON |
| 401 | no session, or an unknown or expired one; wrong email or password at login |
| 403 | sign-up is closed; a missing or wrong `X-CSRF-Token`; the user may not do this |
| 415 | the body of sign-up or login is not `application/json` |
| 503 | the user store (PostgreSQL) is unavailable; the cause is not shown |

## Not yet

- Login throttling per account or address (brute force is slowed by
  argon2id only).
- Invites, project roles and personal API tokens: m3-007.
- OIDC sign-in: an `AuthProvider` plugin (docs/design.md → Extension points).
