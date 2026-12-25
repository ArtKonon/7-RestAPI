# LibraTrack

LibraTrack is a library catalog service in Go. It has a JSON REST API for books,
authors, categories, copies, loans and accounts, and a server-rendered web UI
(templ + htmx) to browse and edit the catalog. Data lives in PostgreSQL; the schema
comes only from SQL migrations.

The project started as a course assignment. The assignment text is kept unchanged in
[docs/assignment.md](docs/assignment.md); [Course contract](#course-contract) explains
how the two fit together.

## Features

- **Catalog API:** books with a category, several authors, a status and a price;
  copies and their availability; categories; authors.
- **Accounts and roles:** `reader`, `librarian`, `admin`. JWT bearer tokens for the
  API, a session cookie for the web UI.
- **Loans (API):** librarians lend a copy to a reader by email, see who has it and take
  it back; readers see their own loans. A book with a copy on loan cannot be deleted.
- **Web UI:** book and author lists with live search, 50 rows per page; create, edit
  and delete books, edit authors, sign in, create an account.
- **API reference:** OpenAPI 3 specification with Swagger UI at `/swagger/index.html`.
- **Security:** only librarians and admins change the catalog, and the server does not
  start without a strong `JWT_SECRET`.

## Quick start

Requirements: Docker with Compose 2.24 or later.

```sh
cp .env.example .env          # then set JWT_SECRET, ADMIN_EMAIL and ADMIN_PASSWORD
docker compose up --build     # PostgreSQL 16 and the server on localhost:8080
```

Without `ADMIN_EMAIL` and `ADMIN_PASSWORD` the server creates no admin account: then
nobody can give the librarian role, and nobody can change the catalog. `ADMIN_EMAIL`
alone makes an existing account admin.

At startup the server applies the migrations (they include demo data), creates or
promotes the admin account from `ADMIN_EMAIL` and `ADMIN_PASSWORD`, and listens on
`PORT`.

In Compose the server reads the settings from `.env`, but `docker-compose.yml` sets
`DATABASE_URL` (the database host is `postgres` there) and `PORT` (it must match the
port mapping). The data stays in the `postgres_data` volume after
`docker compose down`; `docker compose down -v` deletes it. PostgreSQL is open only to
this computer, because its password is in `docker-compose.yml`.

- Web UI: <http://localhost:8080/>
- Swagger UI: <http://localhost:8080/swagger/index.html>
- Health check: <http://localhost:8080/health>

An API session (needs `jq`):

```sh
TOKEN=$(curl -s localhost:8080/api/v1/auth/login -H 'Content-Type: application/json' \
  -d '{"email":"admin@example.com","password":"your-admin-password"}' | jq -r .token)

curl -s localhost:8080/api/v1/books -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"title":"The Go Programming Language","isbn":"9780134190440","category_id":1,"author_ids":[1]}'
```

## Container image

CI publishes the server from `main` as `ghcr.io/artkonon/libratrack`, for amd64 and
arm64. To run it, a computer needs only Docker, `docker-compose.yml` and `.env`, not the
source code:

```sh
docker compose pull app            # download the newest image; repeat it to update
docker compose up -d --no-build
```

| Tag | Image |
|---|---|
| `latest` | the newest build of `main` |
| `sha-<commit>` | the build of one commit, for example `sha-9fd929a` |

- The data stays in the `postgres_data` volume when the image changes.
- To run another version, change the tag in `docker-compose.yml`. An older image does not
  start on a database that already has newer migrations.
- `docker compose up --build` gives your own build the name of the published image;
  `docker compose pull app` brings the published one back.

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `DATABASE_URL` | `postgres://libratrack:libratrack@localhost:5432/libratrack?sslmode=disable` | PostgreSQL connection; the default matches `docker-compose.yml`. |
| `PORT` | `8080` | HTTP port. |
| `MIGRATIONS_PATH` | `migrations` | Directory with the SQL migrations. |
| `JWT_SECRET` | none, **required** | Signs API tokens and web sessions. At least 32 bytes: `openssl rand -hex 32`. |
| `ADMIN_EMAIL` | empty | This account becomes `admin` at startup. Without `ADMIN_PASSWORD` it must exist, and the log names it: check that it is yours. |
| `ADMIN_PASSWORD` | empty | With `ADMIN_EMAIL`: creates the account if it does not exist (at least 8 characters, at most 72 bytes). An existing account becomes admin only if this is its password; otherwise the server does not start. A new value does not change the password of the account: the server logs a warning. |
| `TRUSTED_PROXIES` | empty | Comma-separated IPs or CIDRs of reverse proxies that may set `X-Forwarded-For`. Empty: the peer address is the client address. |
| `DB_LOG_LEVEL` | `info` | `silent`, `error`, `warn` or `info`; `info` logs every SQL query, without the values in it. |
| `GIN_MODE` | `release` | `debug`, `test` or `release`. |

An invalid value stops the server with a clear message, for example a short
`JWT_SECRET`, an unknown `DB_LOG_LEVEL` or a `TRUSTED_PROXIES` entry that is not an IP
or CIDR.

## Accounts and roles

| Role | Can |
|---|---|
| visitor, no account | read the catalog |
| `reader` | read the catalog and see own loans (`GET /api/v1/me/loans`) |
| `librarian` | also change the catalog, lend and take back copies, see all loans |
| `admin` | also list accounts and change roles |

- Anyone can create a reader account: the web page `/register` or
  `POST /api/v1/auth/register`.
- The first admin comes from `ADMIN_EMAIL` and `ADMIN_PASSWORD`. The last admin cannot
  lose the role: the API answers `409`.
- An admin gives the librarian role through the API:
  `PUT /api/v1/users/{id}/role` with `{"role":"librarian"}`. There is no web page for
  this yet.

## API

The full reference is the Swagger UI at `/swagger/index.html`; its source is
[swagger/openapi.yaml](swagger/openapi.yaml).

| Area | Endpoints | Access |
|---|---|---|
| Health | `GET /health` | public |
| Books | `GET /api/v1/books`, `GET /api/v1/books/{id}` | public |
| | `POST /api/v1/books`, `PUT /api/v1/books/{id}`, `DELETE /api/v1/books/{id}` | librarian, admin |
| Copies | `GET /api/v1/books/{id}/copies`, `GET /api/v1/books/{id}/availability` | public |
| | `POST /api/v1/books/{id}/copies` | librarian, admin |
| Categories, authors | `GET /api/v1/categories`, `GET /api/v1/categories/{id}`, `GET /api/v1/authors`, `GET /api/v1/authors/{id}` | public |
| | `POST /api/v1/categories`, `POST /api/v1/authors` | librarian, admin |
| Accounts | `POST /api/v1/auth/register`, `POST /api/v1/auth/login` | public |
| Loans | `GET /api/v1/me/loans` | any account |
| | `GET /api/v1/loans`, `POST /api/v1/loans`, `POST /api/v1/loans/{id}/return` | librarian, admin |
| Users | `GET /api/v1/users`, `PUT /api/v1/users/{id}/role` | admin |

Common rules:

- Every response except `204` is JSON. Errors use one envelope:
  `{"error":{"code":"not_found","message":"book not found"}}`.
- A path id is an integer from 0 to 4294967295; anything else gives `400 invalid_id`.
- Lists are ordered by id. `GET /api/v1/books` and `GET /api/v1/loans` have pages: `page`
  starts at 1, `limit` is 10 by default and at most 100. The other lists are complete.
- Texts are limited to the size of their columns: 255 characters for titles, names and
  emails, 64 for an ISBN, 100 for an inventory number. A longer text gives `422`.
- An unknown route gives a JSON `404`, an unsupported method a JSON `405`.
- Too many failed sign-ins or registrations give `429` with `Retry-After`.

A librarian lends a copy and takes it back (`TOKEN` as in [Quick start](#quick-start); the
ids and numbers are from the demo data):

```sh
API=localhost:8080/api/v1; AUTH="Authorization: Bearer $TOKEN"

curl -s $API/books/1/copies | jq '.[] | {id, inventory_no}'
curl -s $API/loans -H "$AUTH" -H 'Content-Type: application/json' \
  -d '{"copy_id":1,"user_email":"reader@example.com","due_days":14}'

# The number on the copy tells who has it and gives the id of the loan.
curl -s "$API/loans?active=true&inventory_no=INV-19" -H "$AUTH" | jq '.[] | {id, user_email}'
curl -s -X POST $API/loans/1/return -H "$AUTH"
```

## Development

Requirements: Go 1.26 or later and Docker. Run the server on the host and only
PostgreSQL in Docker:

```sh
docker compose up -d postgres # PostgreSQL 16 on localhost:5432
go run ./cmd/api              # run from the project root: the server reads ./.env
```

Stop the container first (`docker compose stop app`): both use port 8080. Variables
already set in the environment take priority over `.env`. Without a `.env` file the
server reads the environment only.

```sh
go test -race ./...           # without a database: the course contract and the unit tests
gofmt -l . && go vet ./...

# The other tests need PostgreSQL: the pages, the API, the accounts and the SQL. They
# are skipped without TEST_DATABASE_URL. Use a separate database.
docker exec libratrack-postgres createdb -U libratrack libratrack_test
TEST_DATABASE_URL='postgres://libratrack:libratrack@localhost:5432/libratrack_test?sslmode=disable' \
  go test -race ./...
```

- **Templates.** Edit `web/templates/*.templ`, then regenerate the committed
  `*_templ.go` files:
  `go install github.com/a-h/templ/cmd/templ@v0.3.1118 && templ generate -path web/templates`.
- **Migrations.** Add a new numbered pair `migrations/00000N_name.up.sql` and
  `.down.sql`; never edit a migration that is already applied. The server applies new
  migrations at startup; the CLI works too:
  `migrate -path migrations -database "$DATABASE_URL" up`. A new `UNIQUE`, `FOREIGN KEY` or
  `CHECK` rule needs its text in `internal/repository/errors.go` and a case in
  `TestErrorsForTheClient`; the test fails until the case is there.
- **Database tests** use `internal/testdb`: each test runs in a transaction that is
  rolled back or in a schema of its own that is dropped, so nothing is left behind. The
  tests in `internal/app` send HTTP requests to the whole server, as a client does. A new
  route, a page or an API method, must be added to the access table in
  `internal/app/postgres_test.go`; the test fails until it is there.

Project layout:

```text
cmd/api/              entry point: config, migrations, admin account, graceful shutdown
internal/app/         routers: NewRouterWithDB (product) and NewRouter (course contract)
internal/handler/     JSON API handlers; handler/web serves the HTML pages
internal/repository/  the PostgreSQL store (GORM), its errors and the migration runner
internal/auth/        sign-in, registration and their limits; bcrypt passwords, JWT
internal/middleware/  logging, panic recovery, CORS, JWT authentication, roles
internal/ratelimit/   counts attempts in a time window; it knows nothing about sign-in
internal/validate/    limits of texts: length and characters
internal/config/      settings from the environment
internal/model/       data types and the rules of their fields
internal/apierror/    the answer to each error, for the API and the pages; the JSON envelope
internal/testdb/      PostgreSQL for tests: a transaction or a schema for each test
web/                  templ templates and static files (htmx, CSS, form messages)
swagger/              OpenAPI specification and Swagger UI
migrations/           SQL schema and demo data
docs/                 assignment text and code review
```

## CI

| Workflow | What it checks |
|---|---|
| `ci.yml` (course) | the official files match `.github/tests.sha256`; `gofmt`; `go vet`; the course autotests |
| `theme8-check.yml` | static checks; migrations up, down and up again; `go test -race` on a real database with no skipped tests; a curl smoke test of the API, signed in as an admin; a constant number of SELECTs for `GET /api/v1/books` (no N+1) |
| `image.yml` | `go vet`; `go test -race` on a real database; the container image starts on an empty database and serves the API, the pages and the static files. A push to `main` then publishes the [image](#container-image); a pull request does not |

## Course contract

The course autotests call only `app.NewRouter()`. It serves the contract of
[docs/assignment.md](docs/assignment.md), section 3: flat books (`author` and `category`
are strings, `?category=` filters the list) that are kept in memory. These five routes and
their storage are in one file,
[flat_book_handler.go](internal/handler/flat_book_handler.go), and no other code depends
on it. The product server (`cmd/api`) uses `app.NewRouterWithDB()` with the relational
model (`category_id`, `author_ids`) on PostgreSQL.

## Design decisions

- **No public writes.** Only librarians and admins change the catalog, in the API and in
  the web UI. No setting turns this off, so a forgotten setting cannot open the catalog
  to everybody. `JWT_SECRET` has no default value: without it the server does not start.
- **Roles come from the database.** The web UI keeps a signed JWT in an HttpOnly,
  SameSite=Lax cookie for 12 hours; the API uses the same kind of token as a bearer
  token for 24 hours. Both read the account on every request (one query by primary
  key), so a role change or a removed account takes effect at once. The token holds the
  user id and no role.
- **CSRF.** Web forms are checked with Go's `http.CrossOriginProtection`, which uses
  the `Sec-Fetch-Site` and `Origin` headers, so the forms need no tokens. The JSON API
  uses bearer tokens and is not affected.
- **Rate limits.** After 5 failures for one email from one address, or 100 from one
  address, within 15 minutes, sign-in answers `429` with `Retry-After`. The second limit
  is high on purpose: a whole class behind one router has one address, and a few typing
  errors must not lock everybody out. Registration allows 20 attempts per address per
  hour; a typo in the form does not count. The API and the web forms share the counters.
  An attempt takes its place before the password is checked, so parallel requests cannot
  get around the limit. If more than 100 people sign in from one address at the same
  moment, the others get `Retry-After: 1`. An IPv6 client can change its address inside
  its /64 network, so the network counts as one address.
- **One sign-in service.** `auth.Service` checks the limits, the passwords and the tokens.
  The API and the pages only translate its errors into answers. So neither of them can
  forget a limit, and both show the same texts.
- **Admin account.** Registration is public and does not confirm the email, so a
  stranger can own the account of `ADMIN_EMAIL` before it is set. Therefore the server
  gives such an account the admin role only if `ADMIN_PASSWORD` is its password. Without
  `ADMIN_PASSWORD` it gives the role and names the account in the log.
- **Browser protections.** Every response has a strict `Content-Security-Policy`
  (scripts, styles and requests only from this server, no inline script, no framing),
  `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff` and
  `Referrer-Policy: same-origin`. So all page behavior lives in `web/static/js`, and a
  test fails if a template adds an inline script, event handler or style attribute.
  Swagger UI has its own policy that also allows its CDN.
- **Lists in the web UI.** After a save the list opens on the page that shows the
  changed row. An author has an address with an id, because two authors can have the
  same name. The live search replaces only the results, so the text in the field stays
  while an answer is on its way. The server always sends the whole page, and htmx takes
  the block with the results out of it (`hx-select`). So an address has one answer, and
  the Back button cannot show a part of a page. The price is about 1.5 KB more in each
  search answer: the head, the navigation and the search form.
- **Client address.** Gin trusts every proxy by default; LibraTrack trusts none unless
  `TRUSTED_PROXIES` names them, so a client cannot fake `X-Forwarded-For` to get
  around the limit or to write a false address to the log.
- **Sign-in timing.** An unknown email still runs a bcrypt comparison, so the answer
  time does not tell which emails have accounts.
- **One store, no storage interface.** All SQL is in the methods of one type,
  `repository.Store`. An interface would have only this implementation. A test with a fake
  store checks the fake, not the SQL, so the tests here use a real PostgreSQL. If a second
  implementation appears, an interface is quick to add, and the store does not change for
  it. The course recommends a storage interface; this project leaves it out on purpose.
- **Rules in one place.** `internal/model` checks the fields of a record: required texts,
  lengths, ranges. The database keeps the other rules: allowed statuses and roles, unique
  values, references, one active loan for a copy. The API and the pages use the same store,
  so they follow the same rules and show the same texts.
- **Checks in middleware.** The pages and the API use gin handlers. The cross-site check,
  the size limit of a form, the session and the role check are middleware of a group of
  routes, so a new page gets them from its group.
- **Schema only through migrations.** There is no ORM auto-migration; the database tests
  apply the same SQL migrations as the server.
- **Deleting a book.** While a copy is on loan, the delete gives `409`: the loan is the
  only record of who has the copy. When every copy is back, the book is deleted together
  with its copies and loan history. A database trigger keeps the rule, so no other code
  path can break it. To keep the history, set the status to `archived` instead.
- **Container image.** A static binary on distroless (no shell), run as a non-root
  user. Templates, static files and Swagger UI are embedded in the binary, so the
  image holds only the binary and `migrations/`.
- **Errors.** An error that a client can cause gives `404`, `409` or `422` with a text for
  the client, for example "a book with this ISBN already exists". Each database rule that
  a client can break has its text in `internal/repository/errors.go`. One table in
  `internal/apierror` gives the status of each error, for the API and for the pages. Any
  other error, and a panic, gives a generic `500`; the details go only to the log. A form
  that could not be saved comes back with the typed values.
- **Personal data in logs.** The SQL log holds no values, because they include emails and
  password hashes. The request log leaves out the query string: it holds searches and,
  for the loan list, the email of a reader. A panic is logged without the request,
  because its headers hold the session cookie.
- **Loan list.** A filter without a value gives `400`, not all loans: a script that lost
  the inventory number must not take back another copy.
- **Changes to files of the course.** The theme 8 check needs the module name
  `libratrack`, while the course template uses `homework`. So
  `internal/app/helpers_test.go` imports `libratrack/internal/app`, and
  `.github/tests.sha256` records this change. The original smoke test in
  `theme8-check.yml` starts the server without `JWT_SECRET` and writes without a token.
  The server allows neither, so the test now sets a random secret, signs in as an admin
  and sends the token with every write. All its checks stay; new ones cover the sign-in
  and a write without a token (`401`).
- **English UI.** Browsers write their own validation messages in the language of the
  operating system; `web/static/js/forms.js` replaces them with English text. The
  server checks every form again.
- **HTTPS.** The application speaks plain HTTP; run it behind a proxy that ends TLS
  and sends `Strict-Transport-Security`, and list that proxy in `TRUSTED_PROXIES`.

## Known limitations

- The rate limiters keep their counters in memory: a restart resets them, and
  several instances do not share them. A shared store (for example Redis) is needed
  for more than one instance.
- The registration answer shows whether an email is taken; hiding it needs email
  confirmation.
- A token stays valid until it expires: sign-out only deletes the browser cookie.
  A role change or a removed account takes effect at once, but there is no way yet
  to end one session or to change a password.
- Loans and account administration have no web pages; they work through the API.
- The book form takes the names of the authors, one on each line (a comma can be a part
  of a name, as in "King, Stephen"). If two authors have the same name, a
  new book gets the one that was added first; the API takes author ids.
- Price is a `NUMERIC(10,2)` column but a `float64` in Go, rounded to cents.
- Without JavaScript, browser validation messages use the language of the operating
  system.

## License

MIT, see [LICENSE](LICENSE).
