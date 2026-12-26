# Security Audit Report

Date: 2026-12-26. Scope: the server that `go run ./cmd/api` starts
(`app.NewRouterWithDB`): the JSON API, the web UI, the configuration and the database
layer. The course router (`app.NewRouter`) has no accounts and is out of scope, except for
finding 16. The access rules are in [security_design.txt](security_design.txt). The details
of each fix are in the git history of this file.

The report has 41 findings:

| Status | Findings | Meaning |
|---|---|---|
| Open | 2 | A known gap. The text says what to do. |
| Accepted | 3 | A known trade-off that stays on purpose. |
| Fixed | 36 | The code closes the gap. The table names the tests and says where a test is missing. |

All findings with the severity High or Medium are fixed. The open and the accepted findings
are Low.

## Open

### 32. The `Secure` cookie flag depends on a client header

Severity: Low.

- **Problem.** The session cookie gets the `Secure` flag only when the request has the
  header `X-Forwarded-Proto: https`. The server accepts this header from every client, not
  only from the proxies in `TRUSTED_PROXIES`.
- **Risk.** An HTTPS proxy may not send the header. Then the cookie has no `Secure` flag,
  and the browser sends it over plain HTTP too. A person who can read this traffic can use
  the session until the user signs out, for 12 hours at most. A client that sends a false
  header changes only its own cookie.
- **Why it is open.** The flag cannot always be on: the server itself speaks plain HTTP,
  for example on localhost. The fix is a new setting, for example `COOKIE_SECURE`.
- **Until then.** The HTTPS proxy must send `X-Forwarded-Proto: https` and
  `Strict-Transport-Security`.

### 35. No automatic check for vulnerable dependencies

Severity: Low.

- **Problem.** No tool reports a new vulnerability in a dependency: CI does not run
  `govulncheck`, and the Dependabot alerts on GitHub are off.
- **State on 2026-12-26.** `govulncheck` names two libraries that the code can reach. The
  SQL injection in `pgx` 5.5.5 (GO-2026-5004) needs the simple query protocol and a
  dollar-quoted text in a query; the server has neither. The memory problem in `quic-go`
  0.59.0 (GO-2026-5676) needs HTTP/3, which the server does not offer. The image is built
  with Go 1.26.12, and the scan finds nothing in its standard library. Older patch releases
  of Go have known problems: with Go 1.27.1 the scan names 14 more, all fixed in 1.27.5.
- **Risk.** A vulnerable version can stay in the server, and nobody knows it. A new setting
  or a new query can open one of the two problems.
- **What to do.** Update `pgx` to 5.9.2 and `quic-go` to 0.59.1, turn the alerts on and add
  `govulncheck` to CI. Build with the newest patch release of Go.

## Accepted

### 22. Rate limiters are per instance and in memory

Severity: Low.

- **Trade-off.** The counters of sign-ins and registrations are in the memory of the
  server. A restart clears them. Two instances do not share them, so a client has twice as
  many attempts.
- **Why it is acceptable.** The server runs as one instance, and the limits need no other
  service. More instances need a shared store, for example Redis.

### 23. CORS allows every origin

Severity: Low.

- **Trade-off.** Every response has `Access-Control-Allow-Origin: *`, so a script on any
  site can read the public catalog. In the [course contract](docs/assignment.md) every
  response must have this header, and `*` is the simplest value.
- **Why it is acceptable.** Such a script can do only what every visitor can do. The API
  does not use the session cookie: it needs a bearer token, and other sites do not have
  it. A script cannot read the answer to a request with cookies: browsers refuse this when
  the value is `*`. The web UI refuses changes from other sites (finding 9).

### 24. Registration shows whether an email is taken

Severity: Low.

- **Trade-off.** A registration with a used email gets `409` (`duplicate_email` in the API)
  and the text "an account with this email already exists". So a stranger can find out
  whether an email has an account.
- **Why it is acceptable.** To hide this, the server must confirm each email, and it sends
  no email. The limit of registrations (finding 21) allows only 20 such attempts per
  address per hour. Sign-in does not show it (finding 6).

## Fixed

The column "Tests" names the tests that fail when the protection is not there. This was
checked for each Go test in it: the protection was taken out of a copy of the code, and the
test failed.

| # | Finding | Severity | What the code does now | Tests |
|---|---|---|---|---|
| 1 | Password hashes in API responses | High | The JSON of an account has the id, the email, the role and two dates. `json:"-"` in `internal/model/user.go` keeps the password hash out. | `TestAPIAccounts` |
| 2 | Catalog writes without authentication | High | Only a librarian or an admin can change the catalog, in the API and in the web UI. No setting turns this off. | `TestAccessToEveryRoute`, `TestRequireEditor`, `TestProtectedWebRoutesSendAnonymousVisitorsToSignIn`, the smoke test in `.github/workflows/theme8-check.yml` |
| 3 | No role checks (RBAC) | High | `AuthMiddleware` checks the bearer token, then `RequireRole` checks the role. The API answers `401` without a valid token and `403` for a role that is not allowed. | `TestAuthMiddleware`, `TestRequireRoleTable`, `TestAccessToEveryRoute` |
| 4 | SQL injection in the role update | High | An id in the path is an integer from 0 to 4294967295, or the API answers `400`. Every query takes the values as parameters. A database constraint allows only the three roles. | `TestPathID`, `TestAPIAddressesNeedAKnownID`, `TestErrorsForTheClient` |
| 5 | Weak or missing JWT secret, loose token checks | High | The server does not start without a `JWT_SECRET` of at least 32 bytes. A token needs a valid HS256 signature and an expiry time. | `TestLoad_RejectsUnsafeSettings`, `TestUserByTokenRefusesBadTokens`, `TestAuthMiddleware` |
| 6 | Account enumeration through sign-in | Medium | An unknown email, a malformed email and a wrong password get the same `401` with the same text. Without an account the server compares the password with a dummy hash, so the answer takes about the same time. | `TestAPISignInIsLimited`, `TestLoginRejectsBadCredentialsTheSameWay`, `TestSignInWithoutAnAccountTakesTime` |
| 7 | Password guessing (no sign-in limit) | Medium | One address can fail 5 times for one email and 100 times in all within 15 minutes, in the API and the web forms together. Then sign-in answers `429` with `Retry-After`, also for the right password. A wrong current password in a change of the password counts too. | `TestAPISignInIsLimited`, `TestLoginLimitHoldsForParallelGuesses`, `TestSignInLimitOfAnAccount`, `TestSignInLimitOfAnAddress`, `TestPasswordChangeNeedsTheCurrentPassword` |
| 8 | Client address spoofing with `X-Forwarded-For` | Medium | The client address is the peer address. `X-Forwarded-For` counts only from the proxies in `TRUSTED_PROXIES`. An invalid entry there stops the server at startup. | `TestClientIPTrustsOnlyConfiguredProxies`, `TestLoad_RejectsUnsafeSettings` |
| 9 | Cross-site request forgery on web forms | Medium | The web UI refuses a POST or a DELETE from another site with `403` (`http.CrossOriginProtection`). The session cookie is `SameSite=Lax`, and sign-out is a POST. | `TestWebFormsRejectCrossSiteRequests`, `TestLoginStartsSessionAndRedirects` |
| 10 | Open redirect after sign-in | Medium | The `next` parameter accepts only a local path without a backslash. For any other value `/books` opens. | `TestSafeNextAcceptsOnlyLocalPaths`, `TestSignInNeverRedirectsToAnotherSite` |
| 11 | Mass assignment through model binding | Medium | Registration and sign-in read only the email and the password from the body. Every new account is a reader. | `TestAPIAccounts` |
| 12 | Password length: 500 errors and weak passwords | Medium | A new password has at least 8 characters and at most 72 bytes, or the answer is `422`. The server never trims it. | `TestValidatePassword`, `TestRegisterShowsFormErrors`, `TestPasswordChangeNeedsTheCurrentPassword`, `TestAPISignInIsLimited` (no trimming) |
| 13 | No way to create the first admin safely | Medium | At startup the server creates the admin from `ADMIN_EMAIL` and `ADMIN_PASSWORD`, or gives the role to an existing account (finding 28). | `TestEnsureAdmin` |
| 14 | Slow clients and large bodies (no timeouts or limits) | Medium | The server has timeouts: 5 s for the header, 15 s for the request, 30 s for the answer, 60 s for an idle connection. A JSON body and a web form are at most 1 MiB. | `TestAPIRefusesInvalidBooks`, `TestFormsAreLimitedInSize`; no test for the timeouts |
| 15 | Internal details in error responses | Medium | An error that a client can cause gets a text of the application. Any other error, and a panic, gets a generic `500`; the details go only to the log. | `TestAPIHidesDatabaseErrors`, `TestPagesHideDatabaseErrors`, `TestErrorsForTheClient`, `TestRecoveryLogsAPanicOnceAndWithoutTheRequest` |
| 16 | Data race in the in-memory catalog of the course router | Medium | Every book request of the course router holds a lock until its answer is written (`internal/handler/flat_book_handler.go`). | `TestStage5_ConcurrentReadsAndWritesAreRaceFree`, `TestStage5_ConcurrentCreatesGetUniqueIDs` (with `-race`) |
| 17 | Third-party script loaded without integrity check | Low | The pages load htmx from this server. Swagger UI comes from cdn.jsdelivr.net: one fixed version with `integrity` hashes. | `TestPagesHaveNoInlineScriptsOrStyles` (htmx); no test for the hashes |
| 18 | Passwords in logs | Low | The request log never holds the body of a request or an answer, and a password travels only in a body. | `TestFormsSendWhatTheServerReads` (the forms use POST); no test for the log |
| 19 | API role changes took effect only at the next sign-in | Medium | The server reads the account of the token from the database on every request. So a new role or a removed account takes effect at once. The token holds no role. | `TestAuthMiddleware`, `TestRoleIsReadOnEveryRequest`, `TestTokenHoldsOnlyTheUserAndTheTime` |
| 20 | No security headers (clickjacking, script injection) | Medium | Every response has `Content-Security-Policy`, `X-Frame-Options`, `X-Content-Type-Options` and `Referrer-Policy`. The policy allows no inline script and no framing. | `TestSecurityHeaders` |
| 21 | Registration had no rate limit | Low | One address can register 20 times per hour, in the API and the web form together. Then the answer is `429` with `Retry-After`. A taken email counts, but a malformed email or a password of a wrong length does not. | `TestRegisterIsLimitedPerAddress`, `TestRegistrationLimit` |
| 25 | Emails and password hashes in the SQL log | Medium | The SQL log shows the queries without the values, on every level. The request log leaves out the query string, because it can hold an email. | `TestSQLLogHidesValues`, `TestLoggerOmitsTheQueryString` |
| 26 | Deleting a book erased active loans | Medium | A database trigger (`migrations/000006_keep_active_loans.up.sql`) refuses to delete a loan that is not returned, so the delete of its book gets `409`. When every copy is back, a delete removes the book together with its loan history. | `TestDeleteBook`, `TestPostgresAPI_LoanCycle`, `TestDeleteBookExplainsARefusal` |
| 27 | Input that the database rejects gave a 500 | Low | The store checks every book, author, category and copy before it writes it (`Normalize` in `internal/model`): `422`. A wrong query parameter of the API gets `400`. A value that only the database refuses gets `422` too. | `TestNormalizeRules`, `TestAPIRefusesInvalidBooks`, `TestAPIChecksAuthorsCategoriesAndCopies`, `TestAPILists`, `TestErrorsForTheClient` |
| 28 | `ADMIN_EMAIL` promoted an account that a stranger may have created | Medium | An existing account becomes admin only if `ADMIN_PASSWORD` is its password. Otherwise the server does not start and names the account. | `TestEnsureAdmin` |
| 29 | Parallel requests got around the sign-in limit | Medium | An attempt takes its place in the limit before the server checks the password. All addresses of one IPv6 /64 network count as one client. The limiter keeps a hash of the email, not the email. | `TestLoginLimitHoldsForParallelGuesses`, `TestRegisterIsLimitedPerAddress`, `TestLimiterHoldsForParallelAttempts`, `TestNetworkOf`, `TestSignInKeys` |
| 30 | The last administrator could lose the role | Low | The last admin keeps the role: the API answers `409`. Two admins who demote each other at the same moment cannot both succeed. | `TestUpdateRoleKeepsTheLastAdmin`, `TestChangesAtTheSameMoment`, `TestRoleIsReadOnEveryRequest` |
| 31 | Sign-out did not revoke the token | Low | Every token holds the session version of its account. A sign-out, a change of the password and a reset by an admin raise the version, and the server refuses a token with another one. | `TestNewPasswordAndSignOutEndEverySignIn`, `TestAnEndedSessionCannotEndANewOne`, `TestLogoutClearsSession`, `TestUserByToken` |
| 33 | Line breaks from the address reached the request log | Low | The log holds the path as it was sent (escaped), so it cannot start a new line. | `TestLoggerWritesOneLineForEveryAddress` |
| 34 | Compose opened the PostgreSQL port on every interface | Low | `docker-compose.yml` opens the port only on `127.0.0.1`. | no automatic test |
| 36 | The email of the user stayed in the browser after sign-out | Low | htmx keeps no copies of visited pages (`historyCacheSize` in `web/templates/page.templ`). | `TestPagesLeaveNoCopiesInTheBrowser` |
| 37 | One person could lock everybody at a shared address out | Medium | The limit of an address is 100 failed sign-ins, so the typing errors of some people do not close sign-in for the others. The limit of 5 for one email stays. | `TestSignInLimitOfAnAddress`, `TestSignInLimitOfAnAccount` |
| 38 | Swagger UI kept the token in the browser | Low | Swagger UI does not store the bearer token (`swagger/init.js`). A reload of the page forgets it. | `TestSwaggerDoesNotKeepTheToken` |
| 39 | The panic log could hold the session cookie | Low | Only the handler of the application logs a panic, without the request. | `TestRecoveryLogsAPanicOnceAndWithoutTheRequest` |
| 40 | A new `ADMIN_PASSWORD` was ignored without a message | Low | `ADMIN_PASSWORD` never changes the password of an existing account. If it is not the password of the admin account, the server logs a warning at startup and names the page `/account`. | `TestEnsureAdmin` |
| 41 | The Back button brought back a typed password after sign-out | Medium | `web/static/js/forms.js` clears the password fields when the user leaves a page. | `TestPagesLeaveNoCopiesInTheBrowser` (it finds the listener in the script, but does not run it) |

### What is left after a fix

- **7, 37.** One address can try 100 passwords in 15 minutes across different accounts. The
  limits count per address, so a person with many addresses has more attempts.
- **17, 20.** Swagger UI still needs cdn.jsdelivr.net. The policy of its pages allows this
  CDN and inline styles, but no inline script and no framing.
- **25.** Logs from before the fix still hold emails and password hashes. Create the
  container again or delete the old log files.
- **25.** PostgreSQL has its own log, and it holds the values of a refused row: the email
  when somebody registers a taken one, and the whole account with the password hash when an
  admin sends an unknown role. The PostgreSQL setting `log_error_verbosity=terse` stops this.
- **28.** With `ADMIN_EMAIL` alone there is no password to compare. The account gets the
  role, and the log has a warning with its id and creation date.
- **29.** All link-local IPv6 clients (`fe80::`) share one counter, as the clients behind
  one NAT do.
- **31.** There is no table of sessions, so a sign-out ends all sign-ins of the account, not
  only the one in this browser.
- **31.** If the database fails, a sign-out only deletes the cookie. The answer is `500` and
  says so.
- **34.** A database container that was created before the change keeps the old port until
  `docker compose up -d` creates it again.
- **36.** Copies that an older version saved stay in a browser until the first search there.
- **37.** After 100 failed sign-ins the address is closed for everybody behind it, for up to
  15 minutes. So one person can still do this on purpose.
- **41.** The Back button can still show the last pages of the user, with the email in the
  navigation. Every change from them needs a new sign-in.
