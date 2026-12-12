# m1-008 verification

Run on 2026-12-12 by the builder (`sk/awesome-euler-swtk1f`).

| Verification step | Command / test | Result |
| --- | --- | --- |
| argon2id password hashing | `internal/identity/local`: `TestArgon2idKnownAnswer` (exact PHC string from argon2-cffi, and an argon2-cffi hash with other parameters verifies), `TestPasswordIsStoredAsArgon2id`, `TestDefaultParams` (m=19456,t=2,p=1, OWASP minimum), `TestParseHashRejectsMalformed`, `TestLogInSpendsAHashOnUnknownEmails`; through PostgreSQL and HTTP: `TestBootstrapAuth` (`cmd/gumption`, `-tags integration`) reads `users.password_hash` = `$argon2id$v=19$m=19456,t=2,p=1$...` | pass |
| HTTP-only session cookie | `TestSignUpStartsASession`, `TestSessionCookieIsSecureOverHTTPS` (`internal/api/server`); `TestBootstrapAuth` (Set-Cookie has HttpOnly, SameSite=Lax, Path=/); Playwright `a visitor is sent to login, and logs in and out` reads the browser cookie: `httpOnly` true, `sameSite` Lax | pass |
| CSRF protection | `TestLogOutNeedsTheCSRFToken` (no header, wrong header, near miss: 403, nothing logged out); `TestCheckCSRF`, `TestCSRFTokenIsBoundToTheSession`; JSON-only login and sign-up: `TestSignUpErrors` (form post and text/plain: 415); `TestBootstrapAuth` (DELETE without the header: 403); `App.test.tsx` (the client sends `X-CSRF-Token` on DELETE only) | pass |
| `identity.Authorize` is the only authorisation check (arch test) | `TestAuthorizeIsTheOnlyCheck` (walks every non-test Go file outside `internal/identity`: no role field read in a condition, no `Principal` constructed) with its canary `TestRoleViolationsCatches`; `TestEveryProtectedOperationRefusesAnonymous`, `TestRoutesMatchContract`, `TestEveryPermissionIsAnAction` (`internal/api/server`) | pass |
| Coverage for internal/identity at least 90% | `just test-integration && just coverage origin/main` | `internal/identity` 100.0%; all floors met, no module dropped (api 97.4%, cmd 93.7%, metastore 89.4%) |
| First user becomes admin; sign-up then closes | `TestFirstSignUpBecomesAdminAndClosesSignUp`, `TestFirstUser`, `TestConcurrentFirstUsers` (8 concurrent sign-ups: exactly 1 user), `TestBootstrapAuth`, Playwright `signup.setup.ts` | pass |
| UI and API require a session | `TestUnauthenticatedRequestsAreRefused`; Playwright: `/` redirects to `/signup` on a new install and to `/login` after; `the API refuses requests without a session` | pass |
| Mutation checks | `LOCK TABLE users` removed: `TestConcurrentFirstUsers` fails 3/3. CSRF check disabled in `authorize`: `TestLogOutNeedsTheCSRFToken` fails. `Authorize` allows everything: `TestAuthorize` fails. | all caught |
| Mutations (review round 1) | `argon2.IDKey` → `argon2.Key` (argon2i): `TestArgon2idKnownAnswer` fails. 128-bit session tokens: `TestTokensAreRandom` fails (literal 32 bytes / 43 characters). | caught |
| Whole gate | `./scripts/verify.sh` (`just check`, with contracts and gitleaks) | exit 0 |
| Playwright smoke (real binary, fresh PostgreSQL + ClickHouse containers) | `PLAYWRIGHT_CHROMIUM_EXECUTABLE=/opt/pw-browsers/chromium just e2e` | 11 passed |

## Screenshots (Playwright against the real binary)

- Sign-up on a new install: `signup-light.png`, `signup-dark.png`
- Login: `login-chromium.png`, `login-chromium-dark.png`
- Wrong password: `login-error-chromium.png`, `login-error-chromium-dark.png`
- Logged in (user name and Log out in the header): `overview-chromium.png`, `overview-chromium-dark.png`
