# Security Audit Report

Scope: the server started with `go run ./cmd/api` (`app.NewRouterWithDB`): the JSON
API, the web UI, configuration and the database layer. The in-memory course router
(`app.NewRouter`) has no accounts and is out of scope.

Date: 2026-12-25. Code: the changes after commit `067e11b`. The access rules are in
[security_design.txt](security_design.txt).

Status values: **Fixed** (the code closes the issue, and a test checks it where a test
is possible), **Open** (a known gap with a recommendation), **Accepted** (a known
trade-off, kept on purpose).

## Summary

| # | Finding | Severity | Status |
|---|---|---|---|
| 1 | Password hashes in API responses | High | Fixed |
| 2 | Catalog writes without authentication | High | Fixed |
| 3 | No role checks (RBAC) | High | Fixed |
| 4 | SQL injection in the role update | High | Fixed |
| 5 | Weak or missing JWT secret, loose token checks | High | Fixed |
| 6 | Account enumeration through sign-in | Medium | Fixed |
| 7 | Password guessing (no sign-in limit) | Medium | Fixed |
| 8 | Client address spoofing with `X-Forwarded-For` | Medium | Fixed |
| 9 | Cross-site request forgery on web forms | Medium | Fixed |
| 10 | Open redirect after sign-in | Medium | Fixed |
| 11 | Mass assignment through model binding | Medium | Fixed |
| 12 | Password length: 500 errors and weak passwords | Medium | Fixed |
| 13 | No way to create the first admin safely | Medium | Fixed |
| 14 | Slow clients and large bodies (no timeouts or limits) | Medium | Fixed |
| 15 | Internal details in error responses | Medium | Fixed |
| 16 | Data race in the in-memory catalog of the course router | Medium | Fixed |
| 17 | Third-party script loaded without integrity check | Low | Fixed |
| 18 | Passwords in logs | Low | Fixed |
| 19 | API role changes took effect only at the next sign-in | Medium | Fixed |
| 20 | No security headers (clickjacking, script injection) | Medium | Fixed |
| 21 | Registration had no rate limit | Low | Fixed |
| 22 | Rate limiters are per instance and in memory | Low | Accepted |
| 23 | CORS allows every origin | Low | Accepted |
| 24 | Registration shows whether an email is taken | Low | Accepted |
| 25 | Emails and password hashes in the SQL log | Medium | Fixed |
| 26 | Deleting a book erased active loans | Medium | Fixed |
| 27 | Input that the database rejects gave a 500 | Low | Fixed |
| 28 | `ADMIN_EMAIL` promoted an account that a stranger may have created | Medium | Fixed |
| 29 | Parallel requests got around the sign-in limit | Medium | Fixed |
| 30 | The last administrator could lose the role | Low | Fixed |
| 31 | Sign-out does not revoke the token | Low | Open |
| 32 | The `Secure` cookie flag depends on a client header | Low | Open |
| 33 | Line breaks from the address reached the request log | Low | Fixed |
| 34 | Compose opened the PostgreSQL port on every interface | Low | Fixed |
| 35 | No automatic check for vulnerable dependencies | Low | Open |
| 36 | The email of the user stayed in the browser after sign-out | Low | Fixed |
| 37 | One person could lock everybody at a shared address out | Medium | Fixed |
| 38 | Swagger UI kept the token in the browser | Low | Fixed |
| 39 | The panic log could hold the session cookie | Low | Fixed |
| 40 | A new `ADMIN_PASSWORD` was ignored without a message | Low | Fixed |

## Fixed

### 1. Password hashes in API responses
- Severity: High. Status: Fixed.
- Finding: serializing the user model directly could return the password hash.
- Fix: `User.PasswordHash` has `json:"-"` (`internal/model/user.go`), so no answer can hold
  it. The JSON of an account has the id, the email, the role and two dates.
- Test: `TestAPIAccounts` looks for the password and its hash in every answer about an
  account.

### 2. Catalog writes without authentication
- Severity: High. Status: Fixed.
- Finding: an earlier version of this report called the book routes protected while
  they were open. Writes to books, copies, categories and authors were public.
- Fix: these routes are in one group with `AuthMiddleware` and
  `RequireRole(librarian, admin)`. The web forms use the same rule through
  `RequireEditor`.
- Until 2026-12-25 the setting `REQUIRE_AUTH_FOR_WRITES=false` made these routes public,
  for demos and for the smoke test of the course. The setting is removed, so a forgotten
  value cannot open the catalog. The smoke test signs in as an admin.
- Tests: `TestAccessToEveryRoute` (every route of the API and of the web UI for every
  role), `TestRequireEditor`, `TestProtectedWebRoutesSendAnonymousVisitorsToSignIn`,
  `TestBooksPageShowsEditActionsOnlyToEditors`, and the smoke test in
  `theme8-check.yml` (a write without a token gives `401`).

### 3. No role checks (RBAC)
- Severity: High. Status: Fixed.
- Fix: `AuthMiddleware` validates the bearer token and runs before `RequireRole`, which
  answers `401` without a valid token and `403` for a role that is not allowed.
- Tests: `TestAuthMiddleware`, `TestRequireRoleTable`, `TestAccessToEveryRoute`.

### 4. SQL injection in the role update
- Severity: High. Status: Fixed.
- Finding: the `{id}` of `PUT /api/v1/users/{id}/role` went into the SQL text, so
  `1=1` could change every account.
- Fix: the id must be an integer from 0 to 4294967295 (`400 invalid_id` otherwise), and
  the query uses parameters. A constraint of the database allows only the three roles.
- Tests: `TestPathID`, `TestAPIAccounts`, `TestErrorsForTheClient`.

### 5. Weak or missing JWT secret, loose token checks
- Severity: High. Status: Fixed.
- Fix: the server does not start without `JWT_SECRET` or with a secret shorter than
  32 bytes. Only package `config` reads the secret; `auth.Service` gets the checked value.
  Tokens must use HS256 and must have an expiry time, so `alg=none` and tokens without
  `exp` are rejected.
- Tests: `TestLoad_RejectsUnsafeSettings`, `TestUserByTokenRefusesBadTokens`,
  `TestAuthMiddleware`.

### 6. Account enumeration through sign-in
- Severity: Medium. Status: Fixed.
- Fix: an unknown email, a wrong password and a malformed request get the same `401`
  (API) or the same message (web). An unknown email still runs a bcrypt comparison
  with a dummy hash, so the answer time is the same too (`auth.Service`).
- Tests: `TestLoginRejectsBadCredentialsTheSameWay`.

### 7. Password guessing
- Severity: Medium. Status: Fixed.
- Fix: failed sign-ins are counted per client address: 5 for one email and 100 in all
  (finding 37) within 15 minutes. Then sign-in answers `429` with `Retry-After`, even for the right
  password. The API and the web form share the counters, because both sign in through
  `auth.Service`. A sign-in without a password counts too. A successful sign-in resets
  only the counter of that email.
- Tests: `TestAPISignInIsLimited`, `TestLoginLimitHoldsForParallelGuesses` (the API and
  the web form together), `TestSignInLimitOfAnAccount`, `TestSignInCountsOnlyFailures`.

### 8. Client address spoofing with `X-Forwarded-For`
- Severity: Medium. Status: Fixed.
- Finding: Gin trusts every proxy by default, so any client could choose its own
  address, get around the sign-in limit and write a false address to the log.
- Fix: no proxy is trusted unless `TRUSTED_PROXIES` names it; invalid entries stop the
  server at startup.
- The log had no address for a link-local IPv6 client (`fe80::1%en0`), because Gin cannot
  read an address with a zone. Since 2026-12-25 the log shows `fe80::1`.
- Tests: `TestClientIPTrustsOnlyConfiguredProxies`, `TestLoad_RejectsUnsafeSettings`.

### 9. Cross-site request forgery on web forms
- Severity: Medium. Status: Fixed.
- Fix: every page goes through `http.CrossOriginProtection`, which rejects
  cross-site POST and DELETE requests by their `Sec-Fetch-Site` and `Origin` headers.
  The session cookie is `SameSite=Lax` as a second layer, and sign-out is a POST.
- Tests: `TestWebFormsRejectCrossSiteRequests`.

### 10. Open redirect after sign-in
- Severity: Medium. Status: Fixed.
- Fix: the `next` parameter of sign-in and registration accepts only a local path
  without a backslash; `//host`, `/\host` and absolute URLs open the default page
  instead.
- The first fix was incomplete: `/./\host` passed the check, `http.Redirect` shortened
  it to `/\host`, and browsers read that as another site. Found on 2026-12-21, fixed on
  2026-12-22. The new test checks the `Location` header, not only the check function.
- Tests: `TestSafeNextAcceptsOnlyLocalPaths`, `TestSignInNeverRedirectsToAnotherSite`
  (sign-in and registration).

### 11. Mass assignment through model binding
- Severity: Medium. Status: Fixed.
- Fix: registration and sign-in decode into `credentials`, which holds only `email` and
  `password` (`internal/handler/auth_handler.go`). A `role` field in the body is ignored;
  every new account is a reader.
- Tests: `TestAPIAccounts` (sends `"role":"admin"`).

### 12. Password length
- Severity: Medium. Status: Fixed.
- Finding: a password over 72 bytes made bcrypt fail with `500`; any length was
  accepted; the password was trimmed silently.
- Fix: passwords must have at least 8 characters and at most 72 bytes, and are used
  exactly as given. Emails are checked with `net/mail` and stored in lower case.
- Tests: `TestValidatePassword`, `TestNormalizeEmail`, `TestRegister`,
  `TestRegisterShowsFormErrors`.

### 13. No way to create the first admin safely
- Severity: Medium. Status: Fixed.
- Fix: at startup `ADMIN_EMAIL` promotes that account to admin; with `ADMIN_PASSWORD`
  it creates the account if it does not exist. No manual SQL is needed. Finding 28
  limits which existing account can get the role.

### 14. Slow clients and large bodies
- Severity: Medium. Status: Fixed.
- Fix: the HTTP server has read-header (5 s), read (15 s), write (30 s) and idle (60 s)
  timeouts and shuts down gracefully. JSON bodies are limited to 1 MiB, and since
  2026-12-22 web forms too (`TestFormsAreLimitedInSize`).

### 15. Internal details in error responses
- Severity: Medium. Status: Fixed.
- Fix: a panic becomes `500 internal_server_error` with a generic message; the panic
  value and stack trace go only to the log. A database error that a client can cause
  becomes `404`, `409` or `422` with a text of the application
  (`internal/repository/errors.go`). Every other error is a generic `500`: a page says
  "The server could not complete the request. Try again.", and the reason is only in the
  request log.
- Tests: `TestAPIHidesDatabaseErrors`, `TestPagesHideDatabaseErrors`,
  `TestErrorsForTheClient`, `TestRecoveryLogsAPanicOnceAndWithoutTheRequest`.

### 16. Data race in the in-memory catalog of the course router
- Severity: Medium. Status: Fixed.
- Finding: the in-memory store handed out its own records, so parallel requests could
  read and write the same memory. Only the course router used this store; the server runs
  on PostgreSQL.
- Fix: on 2026-12-02 the store began to return copies. On 2026-12-25 it was removed: the
  course router keeps its books in `FlatBookHandler`, and every request holds a lock
  until its answer is written.
- Tests: `TestStage5_ConcurrentReadsAndWritesAreRaceFree`,
  `TestStage5_ConcurrentCreatesGetUniqueIDs` (run with `-race`).

### 17. Third-party script without integrity check
- Severity: Low. Status: Fixed.
- Fix: htmx is served from `web/static` inside the binary instead of a CDN. Swagger UI
  still comes from cdn.jsdelivr.net, pinned to one version with `integrity` hashes.

### 18. Passwords in logs
- Severity: Low. Status: Fixed.
- Fix: the request log holds the method, path, status, latency, client address, user
  agent and the reason of a server error. Request bodies are never logged, and passwords
  travel only in bodies. The SQL log is finding 25.

### 19. API role changes took effect only at the next sign-in
- Severity: Medium. Status: Fixed.
- Finding: the API took the role from the token. After an admin demoted or removed an
  account, its token kept the old rights for up to 24 hours.
- Fix: `AuthMiddleware` loads the account of the token on every request (one query by
  primary key) and takes the role from the database. A removed account gets `401`.
  The token holds no role. The web UI already worked this way.
- Tests: `TestAuthMiddleware` (cases "role comes from the database" and "removed
  account"), `TestRoleIsReadOnEveryRequest` (the API and the pages),
  `TestTokenHoldsOnlyTheUserAndTheTime`.

### 20. No security headers
- Severity: Medium. Status: Fixed.
- Finding: the pages sent no `Content-Security-Policy` or `X-Frame-Options`, so another
  site could show the sign-in or edit pages in a frame (clickjacking), and nothing
  limited where a page could load scripts from.
- Fix: every response has `Content-Security-Policy`, `X-Frame-Options: DENY`,
  `X-Content-Type-Options: nosniff` and `Referrer-Policy: same-origin`
  (`middleware.SecurityHeaders`). The policy allows scripts, styles and requests only
  from this server, no inline script and no framing (`frame-ancestors 'none'`). The
  inline `onclick` handlers of the author page are gone, and htmx no longer adds an
  inline `<style>`. Swagger UI gets its own policy that also allows its CDN and inline
  styles, but still no inline script and no framing; its start script moved to
  `swagger/init.js`.
- Tests: `TestSecurityHeaders`, `TestPagesHaveNoInlineScriptsOrStyles` (no page may
  use inline scripts, event handlers or style attributes, which the policy would
  block). Checked in Chrome: no policy violations on any page or in Swagger UI.

### 21. Registration had no rate limit
- Severity: Low. Status: Fixed.
- Finding: anyone could create many reader accounts quickly, and each registration
  costs a bcrypt hash.
- Fix: 20 registrations per client address per hour; then `429` with `Retry-After`.
  The API and the web form share the counter. A registration counts when it reaches
  the password hash (a new account or a taken email). A malformed email or a password of
  a wrong length gets `422` and does not count, so a visitor can correct a typo.
- Tests: `TestAPIRegistrationIsLimited`, `TestRegisterIsLimitedPerAddress` (the API and
  the web form together), `TestRegistrationLimit`.

### 25. Emails and password hashes in the SQL log
- Severity: Medium. Status: Fixed (2026-12-22).
- Finding: GORM wrote every query with its values, so the log held the email of each
  sign-in and the bcrypt hash of each new account. The levels `warn` and `error` did
  not help: a registration with a taken email logged the failed `INSERT` with the hash.
- Fix: the log shows a placeholder instead of each value on every level
  (`ParameterizedQueries` in `internal/repository/db.go`).
- The first fix did not cover queries that GORM runs through `Scan`: they log through a
  recorder with a filter of its own. These queries held only ids and limits. The gap was
  found and closed on 2026-12-22, before the loan list with its email filter used `Scan`.
- The request log held the query string, so also the text of every search. It is left out
  since 2026-12-22, because the email filter of the loan list is a part of it.
- Logs written before the fix still hold these values. Recreate the container or delete
  the old log files.
- Tests: `TestSQLLogHidesValues`, `TestLoggerOmitsTheQueryString`.

### 26. Deleting a book erased active loans
- Severity: Medium. Status: Fixed (2026-12-22).
- Finding: deleting a book removed its copies and all their loans, so the only record
  of who has a copy disappeared without an error.
- Fix: a database trigger (`migrations/000006_keep_active_loans.up.sql`) refuses to
  delete a loan that is not returned. The API and the web UI answer `409`. When every
  copy is back, the book is deleted together with its loan history. The rule is in the
  database, so a loan created at the same moment cannot get around it.
- Tests: `TestDeleteBook`, `TestAPIChecksLoans`, `TestDeleteBookExplainsARefusal`.

### 27. Input that the database rejects gave a 500
- Severity: Low. Status: Fixed (2026-12-22).
- Finding: a text longer than its column, a year outside `INTEGER`, a null character or
  invalid UTF-8 reached PostgreSQL and came back as `500`, also through a filter of the
  public book list.
- Fix: the store checks every catalog record against the column limits before it writes it
  (`Normalize` in `internal/model`), so the API and the web forms follow the same rules:
  `422`. A wrong query parameter gives `400`. The store translates the database errors
  that are left into `422`.
- Tests: `TestNormalizeRules`, `TestAPIRefusesInvalidBooks`,
  `TestAPIChecksAuthorsCategoriesAndCopies`, `TestErrorsForTheClient`.

### 28. `ADMIN_EMAIL` promoted an account that a stranger may have created
- Severity: Medium. Status: Fixed (2026-12-22).
- Finding: registration is public and does not confirm the email. A stranger could
  create the account of `ADMIN_EMAIL` first. The next start gave it the admin role and
  kept the stranger's password.
- Fix: an existing account gets the role only if `ADMIN_PASSWORD` is its password.
  Otherwise the server does not start and names the account (id and creation date).
- What is left: with `ADMIN_EMAIL` alone there is no password to compare. The account
  gets the role, and the log has a warning with its id and creation date.
- Tests: `TestEnsureAdmin`.

### 29. Parallel requests got around the sign-in limit
- Severity: Medium. Status: Fixed (2026-12-22).
- Finding: the limiter checked an attempt and counted it in two separate steps. So all
  requests that arrived together passed the check: a live test had 50 of 50 passwords
  checked. Registrations had the same gap. Every IPv6 address was counted separately,
  although one client usually has a whole /64 network. The limiter also kept submitted
  emails of any length: 20 large forms took over 300 MB of memory.
- Fix: an attempt takes its place before the password is checked, in one step with the
  check. A right password or a server error at sign-in frees the place.
  The key holds a SHA-256 hash of the email. IPv6 clients are counted by their /64
  network, because one device can choose any address in it. So all link-local clients
  share one counter, as the clients behind one NAT do.
- Tests: `TestLoginLimitHoldsForParallelGuesses` and `TestRegisterIsLimitedPerAddress`
  (the API and the web form together), `TestLimiterHoldsForParallelAttempts`,
  `TestAPIHidesDatabaseErrors` (server errors do not count), `TestNetworkOf`,
  `TestSignInKeys` (no email in the keys).

### 30. The last administrator could lose the role
- Severity: Low. Status: Fixed (2026-12-22).
- Finding: `PUT /api/v1/users/{id}/role` could demote the only admin. Then nobody could
  manage roles until a restart with `ADMIN_EMAIL`.
- Fix: the API answers `409`. The change locks the account and every admin, so two admins
  who demote each other at the same moment cannot both succeed.
- Tests: `TestUpdateRoleKeepsTheLastAdmin`, `TestChangesAtTheSameMoment`,
  `TestAPIAccounts`.

### 36. The email of the user stayed in the browser after sign-out
- Severity: Low. Status: Fixed (2026-12-22).
- Finding: the live search made htmx save copies of the visited pages in `localStorage`.
  A page of a signed-in user shows the email and the role. The copies stayed after
  sign-out, so the next person at a shared computer could read them.
- Fix: the history cache of htmx is off (`historyCacheSize` in
  `web/templates/page.templ`). The first search after the update deletes old copies.
- Tests: `TestPagesLeaveNoCopiesInTheBrowser`. Checked in Chrome before and after the
  change.

### 33. Line breaks from the address reached the request log
- Severity: Low. Status: Fixed (2026-12-25).
- Finding: the request log printed the decoded path, so `%0A` in an address started a new
  line and could imitate another log entry.
- Fix: the log holds the path as it was sent (escaped).
- Tests: `TestLoggerWritesOneLineForEveryAddress`.

### 34. Compose opened the PostgreSQL port on every interface
- Severity: Low. Status: Fixed (2026-12-25).
- Finding: `docker-compose.yml` published port 5432 with a well-known password, so anyone
  in the same network could read and change the database.
- Fix: the port is open only on `127.0.0.1`. A database container that was created before
  the change keeps the old port until `docker compose up -d` creates it again.

### 37. One person could lock everybody at a shared address out
- Severity: Medium. Status: Fixed (2026-12-25).
- Finding: 20 wrong passwords from one address closed sign-in for that address for 15
  minutes. Behind NAT, and in Docker Desktop, all users have one address.
- Fix: the limit of an address is 100. The limit of 5 for one email stays, so guessing the
  password of one account is not easier. What is left: one address can try up to 100
  passwords in 15 minutes across different accounts.
- Tests: `TestSignInLimitOfAnAddress`, `TestSignInLimitOfAnAccount`.

### 38. Swagger UI kept the token in the browser
- Severity: Low. Status: Fixed (2026-12-25).
- Finding: `persistAuthorization` stored the bearer token in `localStorage`, so the next
  person at a shared computer could use it until it expired.
- Fix: the option is off. A reload of the page forgets the token.
- Tests: `TestSwaggerDoesNotKeepTheToken`.

### 39. The panic log could hold the session cookie
- Severity: Low. Status: Fixed (2026-12-25).
- Finding: Gin wrote its own record of a panic. With `GIN_MODE=debug` it holds the request
  headers. Gin hides only `Authorization`, so the session cookie stayed readable. Every
  panic was also logged twice.
- Fix: only the handler of the application logs a panic, without the request.
- Tests: `TestRecoveryLogsAPanicOnceAndWithoutTheRequest`.

### 40. A new `ADMIN_PASSWORD` was ignored without a message
- Severity: Low. Status: Fixed (2026-12-25).
- Finding: `ADMIN_PASSWORD` is used only to create the account. After a change of the value
  the old password still worked, and nothing told the operator.
- Fix: the server logs a warning at startup. There is no way yet to change a password.
- Tests: `TestEnsureAdmin`.

## Accepted

### 22. Rate limiters are per instance and in memory
- Severity: Low. Status: Accepted.
- The sign-in and registration counters reset on restart and are not shared between
  instances. This is enough for one instance; more instances need a shared store such
  as Redis.

### 23. CORS allows every origin
- Severity: Low. Status: Accepted.
- The course contract requires `Access-Control-Allow-Origin` on every response; `*` is
  the simplest value that meets it. `*` does not allow credentials, so a browser does
  not send the session cookie with such requests, and the API needs a bearer token
  that other sites do not have.

### 24. Registration shows whether an email is taken
- Severity: Low. Status: Accepted.
- The answer `409` "an account with this email already exists" (API code
  `duplicate_email`) tells whether an email has an account. Hiding it needs email
  confirmation, which the project does not have. The registration limit (finding 21) slows
  down such probing to 20 emails per address per hour.

## Open

### 31. Sign-out does not revoke the token
- Severity: Low. Status: Open.
- `POST /logout` deletes the cookie, but the token in it stays valid for up to 12 hours.
- Recommendation: keep a session version in `users` and raise it at sign-out.

### 32. The `Secure` cookie flag depends on a client header
- Severity: Low. Status: Open.
- The flag follows `X-Forwarded-Proto` from any client and ignores `TRUSTED_PROXIES`.
  Behind a proxy that does not send the header the cookie has no `Secure` flag.
- Recommendation: a `COOKIE_SECURE` setting.

### 35. No automatic check for vulnerable dependencies
- Severity: Low. Status: Open.
- Dependabot alerts are off and CI runs no `govulncheck`. `pgx` 5.5.5 has published
  vulnerabilities; the server does not call the affected functions.
- Recommendation: turn the alerts on, add `govulncheck` to CI and update `pgx`.
