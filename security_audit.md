# Security Audit Report

Scope: the server started with `go run ./cmd/api` (`app.NewRouterWithDB`): the JSON
API, the web UI, configuration and the database layer. The in-memory course router
(`app.NewRouter`) has no accounts and is out of scope.

Date: 2026-12-14. Code: the changes after commit `07bd13d`. The access rules are in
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
| 16 | Data race in the in-memory store | Medium | Fixed |
| 17 | Third-party script loaded without integrity check | Low | Fixed |
| 18 | Passwords in logs | Low | Fixed |
| 19 | API role changes took effect only at the next sign-in | Medium | Fixed |
| 20 | No security headers (clickjacking, script injection) | Medium | Fixed |
| 21 | Registration had no rate limit | Low | Fixed |
| 22 | Rate limiters are per instance and in memory | Low | Accepted |
| 23 | CORS allows every origin | Low | Accepted |
| 24 | Registration shows whether an email is taken | Low | Accepted |

There are no open findings.

## Fixed

### 1. Password hashes in API responses
- Severity: High. Status: Fixed.
- Finding: serializing the user model directly could return the password hash.
- Fix: `User.PasswordHash` has `json:"-"`, and handlers answer with a response type that
  holds only `id`, `email` and `role` (`internal/handler/auth_handler.go`).
- Test: `TestRegister_CreatesReaderThatCanSignIn` compares the whole response body.

### 2. Catalog writes without authentication
- Severity: High. Status: Fixed.
- Finding: an earlier version of this report called the book routes protected while
  they were open. Writes to books, copies, categories and authors were public.
- Fix: these routes are in one group with `AuthMiddleware` and
  `RequireRole(librarian, admin)` when `REQUIRE_AUTH_FOR_WRITES` is `true`, which is the
  default. The web forms use the same rule through `RequireEditor`. `false` is meant
  only for demos and the course smoke test; the server logs a warning.
- Tests: `TestProtectedWebRoutesSendAnonymousVisitorsToSignIn`, `TestRequireEditor`,
  `TestBooksPageShowsEditActionsOnlyToEditors`, `TestLoad_Defaults`.

### 3. No role checks (RBAC)
- Severity: High. Status: Fixed.
- Fix: `AuthMiddleware` validates the bearer token and runs before `RequireRole`, which
  answers `401` without a valid token and `403` for a role that is not allowed.
- Tests: `TestAuthMiddleware`, `TestRequireRoleTable`.

### 4. SQL injection in the role update
- Severity: High. Status: Fixed.
- Finding: the `{id}` of `PUT /api/v1/users/{id}/role` went into the SQL text, so
  `1=1` could change every account.
- Fix: the id must be an integer from 0 to 4294967295 (`400 invalid_id` otherwise), the
  role must be one of the three roles, and the query uses parameters.
- Tests: `TestParseID`, `TestStatusAndRoleValidation`, `TestPostgresUserRepository`.

### 5. Weak or missing JWT secret, loose token checks
- Severity: High. Status: Fixed.
- Fix: the server does not start without `JWT_SECRET` or with a secret shorter than
  32 bytes. Tokens must use HS256 and must have an expiry time, so `alg=none` and
  tokens without `exp` are rejected.
- Tests: `TestLoad_RejectsUnsafeSettings`, `TestParseTokenRejectsBadTokens`,
  `TestAuthMiddleware`.

### 6. Account enumeration through sign-in
- Severity: Medium. Status: Fixed.
- Fix: an unknown email, a wrong password and a malformed request get the same `401`
  (API) or the same message (web). An unknown email still runs a bcrypt comparison
  with a dummy hash, so the answer time is the same too (`auth.Authenticate`).
- Tests: `TestLoginRejectsBadCredentialsTheSameWay`.

### 7. Password guessing
- Severity: Medium. Status: Fixed.
- Fix: failed sign-ins are counted per client address: 5 for one email and 20 in all
  within 15 minutes. Then sign-in answers `429` with `Retry-After`, even for the right
  password. The API and the web form share the counters. A successful sign-in resets
  only the counter of that email.
- Tests: `TestLogin_ThrottlesRepeatedFailures`, `TestLogin_SuccessResetsTheAccountCounter`,
  `TestLoginIsThrottledAfterRepeatedFailures`, `TestLoginLimiter`.

### 8. Client address spoofing with `X-Forwarded-For`
- Severity: Medium. Status: Fixed.
- Finding: Gin trusts every proxy by default, so any client could choose its own
  address, get around the sign-in limit and write a false address to the log.
- Fix: no proxy is trusted unless `TRUSTED_PROXIES` names it; invalid entries stop the
  server at startup.
- Tests: `TestClientIPTrustsOnlyConfiguredProxies`, `TestLoad_RejectsUnsafeSettings`.

### 9. Cross-site request forgery on web forms
- Severity: Medium. Status: Fixed.
- Fix: every web route goes through `http.CrossOriginProtection`, which rejects
  cross-site POST and DELETE requests by their `Sec-Fetch-Site` and `Origin` headers.
  The session cookie is `SameSite=Lax` as a second layer, and sign-out is a POST.
- Tests: `TestWebFormsRejectCrossSiteRequests`.

### 10. Open redirect after sign-in
- Severity: Medium. Status: Fixed.
- Fix: the `next` parameter of sign-in and registration accepts only a local path;
  `//host`, `/\host` and absolute URLs open the default page instead.
- Tests: `TestSafeNextAcceptsOnlyLocalPaths`, `TestRegisterIgnoresForeignNext`.

### 11. Mass assignment through model binding
- Severity: Medium. Status: Fixed.
- Fix: registration and sign-in decode into `RegisterRequest` and `LoginRequest`, which
  hold only `email` and `password`. A `role` field in the body is ignored; every new
  account is a reader.
- Tests: `TestRegister_CreatesReaderThatCanSignIn` (sends `"role":"admin"`).

### 12. Password length
- Severity: Medium. Status: Fixed.
- Finding: a password over 72 bytes made bcrypt fail with `500`; any length was
  accepted; the password was trimmed silently.
- Fix: passwords must be 8 to 72 bytes and are used exactly as given. Emails are
  checked with `net/mail` and stored in lower case.
- Tests: `TestValidatePassword`, `TestNormalizeEmail`, `TestRegisterRejectsBadInput`,
  `TestRegisterShowsFormErrors`.

### 13. No way to create the first admin safely
- Severity: Medium. Status: Fixed.
- Fix: at startup `ADMIN_EMAIL` promotes that account to admin; with `ADMIN_PASSWORD`
  it creates the account if it does not exist. No manual SQL is needed.

### 14. Slow clients and large bodies
- Severity: Medium. Status: Fixed.
- Fix: the HTTP server has read-header (5 s), read (15 s), write (30 s) and idle (60 s)
  timeouts and shuts down gracefully. JSON bodies are limited to 1 MiB.

### 15. Internal details in error responses
- Severity: Medium. Status: Fixed.
- Fix: a panic becomes `500 internal_server_error` with a generic message; the panic
  value and stack trace go only to the log. Database errors are translated into
  `404`, `409` or `422` instead of raw driver text.
- Tests: `TestBooks_ValidationAndErrorMapping`, course tests of stage 2.

### 16. Data race in the in-memory store
- Severity: Medium. Status: Fixed.
- Fix: the in-memory repository returns copies, so two requests never write the same
  memory.
- Tests: `TestInMemoryBookRepository_DoesNotShareMemory`,
  `TestInMemoryBookRepository_ConcurrentAccess` (run with `-race`).

### 17. Third-party script without integrity check
- Severity: Low. Status: Fixed.
- Fix: htmx is served from `web/static` inside the binary instead of a CDN. Swagger UI
  still comes from cdn.jsdelivr.net, pinned to one version with `integrity` hashes.

### 18. Passwords in logs
- Severity: Low. Status: Fixed.
- Fix: the request log holds the method, path, status, latency, client address and
  user agent. Request bodies are never logged, and passwords travel only in bodies.

### 19. API role changes took effect only at the next sign-in
- Severity: Medium. Status: Fixed.
- Finding: the API took the role from the token. After an admin demoted or removed an
  account, its token kept the old rights for up to 24 hours.
- Fix: `AuthMiddleware` loads the account of the token on every request (one query by
  primary key) and takes the role from the database. A removed account gets `401`.
  The role in the token is now only information for the client. The web UI already
  worked this way.
- Tests: `TestAuthMiddleware` (cases "role comes from the database", "removed
  account", "database failure"), `TestRoleIsReadOnEveryRequest` (web).

### 20. No security headers
- Severity: Medium. Status: Fixed.
- Finding: the pages sent no `Content-Security-Policy` or `X-Frame-Options`, so another
  site could show the sign-in or edit pages in a frame (clickjacking), and nothing
  limited where a page could load scripts from.
- Fix: every response has `Content-Security-Policy`, `X-Frame-Options: DENY`,
  `X-Content-Type-Options: nosniff` and `Referrer-Policy: same-origin`
  (`middleware.SecurityHeaders`). The policy allows scripts, styles and requests only
  from this server, no inline script and no framing (`frame-ancestors 'none'`). The
  inline `onclick` handlers of the author page moved to `web/static/js/forms.js`, and
  htmx no longer adds an inline `<style>`. Swagger UI gets its own policy that also
  allows its CDN and inline styles, but still no inline script and no framing; its
  start script moved to `swagger/init.js`.
- Tests: `TestSecurityHeaders`, `TestPagesHaveNoInlineScriptsOrStyles` (no page may
  use inline scripts, event handlers or style attributes, which the policy would
  block). Checked in Chrome: no policy violations on any page or in Swagger UI.

### 21. Registration had no rate limit
- Severity: Low. Status: Fixed.
- Finding: anyone could create many reader accounts quickly, and each registration
  costs a bcrypt hash.
- Fix: 20 registrations per client address per hour; then `429` with `Retry-After`.
  The API and the web form share the counter. A registration counts when it reaches
  the password hash (a new account or a taken email); a malformed email or a short
  password does not count, so a visitor can correct a typo.
- Tests: `TestRegister_LimitedPerAddress`, `TestRegister_LimitCountsTakenEmailsButNotTypos`,
  `TestRegisterIsLimitedPerAddress` (web), `TestRegistrationLimiter`.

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
- The answer `duplicate_email` (web: "An account with this email already exists")
  tells whether an email has an account. Hiding it needs email confirmation, which the
  project does not have. The registration limit (finding 21) slows down such probing
  to 20 emails per address per hour.
