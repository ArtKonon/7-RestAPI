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
  API, a session cookie for the web UI. Every account can change its password; an admin
  can reset a forgotten one.
- **Loans (API):** librarians lend a copy to a reader by email, see who has it and take
  it back; readers see their own loans. A book with a copy on loan cannot be deleted.
- **Web UI:** book and author lists with live search, 50 rows per page; create, edit
  and delete books, edit authors, sign in, create an account, change the password.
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
  start on a database that already has newer migrations. To go back, stop the server and
  undo these migrations with the `migrations` folder from the source code of the newer
  version: `migrate -path migrations -database "$DATABASE_URL" down 1` undoes the last one.
  The CLI: `go install -tags postgres github.com/golang-migrate/migrate/v4/cmd/migrate@v4.17.1`.
- If you undo migration `000007`, set a new `JWT_SECRET` too. Without this migration the
  server does not know which tokens were ended, and they would work again until they expire.
- `docker compose up --build` gives your own build the name of the published image;
  `docker compose pull app` brings the published one back.

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `DATABASE_URL` | `postgres://libratrack:libratrack@localhost:5432/libratrack?sslmode=disable` | PostgreSQL connection; the default matches `docker-compose.yml`. |
| `PORT` | `8080` | HTTP port. |
| `JWT_SECRET` | none, **required** | Signs API tokens and web sessions. At least 32 bytes: `openssl rand -hex 32`. |
| `ADMIN_EMAIL` | empty | This account becomes `admin` at startup. Without `ADMIN_PASSWORD` it must exist, and the log names it: check that it is yours. |
| `ADMIN_PASSWORD` | empty | With `ADMIN_EMAIL`: creates the account if it does not exist (at least 8 characters, at most 72 bytes). An existing account becomes admin only if this is its password; otherwise the server does not start. It never changes the password of an existing account: do this at `/account`. |
| `TRUSTED_PROXIES` | empty | Comma-separated IPs or CIDRs of reverse proxies that may set `X-Forwarded-For`. Empty: the peer address is the client address. |
| `DB_LOG_LEVEL` | `info` | `silent`, `error`, `warn` or `info`; `info` logs every SQL query, without the values in it. |
| `GIN_MODE` | `release` | `debug`, `test` or `release`. |

An invalid value stops the server with a clear message, for example a short
`JWT_SECRET`, an unknown `DB_LOG_LEVEL` or a `TRUSTED_PROXIES` entry that is not an IP
or CIDR.

The server speaks plain HTTP. On the internet, run it behind a proxy that ends TLS and
sends `Strict-Transport-Security`. The proxy must also add `X-Forwarded-Proto: https` to
every request: only then the session cookie gets the `Secure` flag. List the proxy in
`TRUSTED_PROXIES`.

## Accounts and roles

| Role | Can |
|---|---|
| visitor, no account | read the catalog |
| `reader` | read the catalog, see own loans (`GET /api/v1/me/loans`), change own password (`/account`) |
| `librarian` | also change the catalog, lend and take back copies, see all loans |
| `admin` | also list accounts, change roles and reset passwords |

- Anyone can create a reader account: the web page `/register` or
  `POST /api/v1/auth/register`.
- Every account can change its password: the web page `/account` or
  `PUT /api/v1/me/password`. All other browsers and API clients of the account must then
  sign in again. "Sign out" ends them too.
- The first admin comes from `ADMIN_EMAIL` and `ADMIN_PASSWORD`. An admin gives the
  librarian role with `PUT /api/v1/users/{id}/role` and `{"role":"librarian"}`. The last
  admin cannot lose the role: the API answers `409`.
- **A user forgot the password.** The server sends no email, so an admin helps:
  `GET /api/v1/users` shows the id of the account, and
  `POST /api/v1/users/{id}/reset-password` returns a temporary password. The user signs in
  with it and changes it at `/account`. After 5 wrong passwords the user still has to wait
  up to 15 minutes; the sign-in page says how long.
- **The only admin lost the password.** Start the server with an `ADMIN_EMAIL` that has no
  account yet and an `ADMIN_PASSWORD`. The server creates this second admin, who then
  resets the password of the first one.
- **The admin changed the password.** Then `ADMIN_PASSWORD` in `.env` is out of date, and
  the server logs a warning at each start. Remove it or set the new password.

Roles and password resets have no web page yet: use Swagger UI or curl.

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
| | `PUT /api/v1/me/password` | any account |
| Loans | `GET /api/v1/me/loans` | any account |
| | `GET /api/v1/loans`, `POST /api/v1/loans`, `POST /api/v1/loans/{id}/return` | librarian, admin |
| Users | `GET /api/v1/users`, `PUT /api/v1/users/{id}/role`, `POST /api/v1/users/{id}/reset-password` | admin |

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

# The demo data has no accounts, so the reader registers first.
curl -s $API/auth/register -H 'Content-Type: application/json' \
  -d '{"email":"reader@example.com","password":"reader-password"}'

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
  `.down.sql`; never edit a migration that is already applied. The files are embedded in
  the binary, and the server applies the new ones at startup; the CLI works too:
  `migrate -path migrations -database "$DATABASE_URL" up`. A new `UNIQUE`, `FOREIGN KEY` or
  `CHECK` rule needs its text in `internal/repository/errors.go` and a case in
  `TestErrorsForTheClient`; the test fails until the case is there.
- **Database tests** use `internal/testdb`: each test runs in a transaction that is
  rolled back or in a schema of its own that is dropped, so nothing is left behind. A new
  route, a page or an API method, must be added to the access table in
  `internal/app/postgres_test.go`; the test fails until it is there.

Project layout:

```text
cmd/api/              entry point: config, migrations, admin account, graceful shutdown
internal/app/         routers: NewRouterWithDB (product) and NewRouter (course contract)
internal/handler/     JSON API handlers; handler/web serves the HTML pages
internal/repository/  the PostgreSQL store (GORM), its errors and the migration runner
internal/auth/        sign-in, sign-out, registration, passwords, the limits; bcrypt, JWT
internal/middleware/  logging, panic recovery, CORS, JWT authentication, roles
internal/ratelimit/   counts attempts in a time window; it knows nothing about sign-in
internal/validate/    limits of texts: length and characters
internal/config/      settings from the environment
internal/model/       data types and the rules of their fields
internal/apierror/    the answer to each error, for the API and the pages; the JSON envelope
internal/testdb/      PostgreSQL for tests: a transaction or a schema for each test
web/                  templ templates and static files (htmx, CSS, form messages)
swagger/              OpenAPI specification and Swagger UI
migrations/           SQL schema and demo data, embedded in the binary
docs/                 assignment text; scores and open points of the project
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

Two files of the course are changed:

- `internal/app/helpers_test.go` imports `libratrack/internal/app`: the theme 8 check needs
  the module name `libratrack`, the course template uses `homework`. The change is recorded
  in `.github/tests.sha256`.
- The smoke test in `theme8-check.yml` started the server without `JWT_SECRET` and wrote
  without a token. The server allows neither, so the test now sets a random secret, signs in
  as an admin and sends the token with every write. All its checks stay; new ones cover the
  sign-in and a write without a token (`401`). The test no longer sets `MIGRATIONS_PATH`,
  because the migrations are in the binary.

## Design decisions

All access rules, limits and protections are in
[security_design.txt](security_design.txt).

**Simple code**

- **One store, no storage interface.** All SQL is in the methods of one type,
  `repository.Store`. An interface would have only this implementation, and a test with a
  fake store checks the fake, not the SQL. If a second implementation appears, an interface
  is quick to add. The course recommends one; this project leaves it out on purpose.
- **Tests like a client.** The tests of the API and the pages send HTTP requests to the whole
  server on a real PostgreSQL. A table lists every route and who may use it. A new route that
  is not in the table fails the test.
- **Each rule in one place.** `internal/model` checks the fields of a record, `auth.Service`
  the passwords, tokens and limits. The database keeps the rules that must hold for parallel
  requests: unique values, references, one active loan for a copy. The API and the pages
  only translate the errors into answers, with one table (`internal/apierror`).
- **Rights belong to a group of routes.** The sign-in, the role and the cross-site check are
  middleware of a group in `internal/app/app.go`, so a new route gets them from its group.
- **One template for a page.** The server always sends the whole page, and htmx takes the
  block with the search results out of it. So an address has one answer, and the Back button
  cannot show a part of a page. The price: a search answer is about 1.5 KB larger.
- **One file to run.** The migrations, the templates, the static files and Swagger UI are
  embedded in the binary. The image holds nothing else: no shell, and a non-root user. The
  schema comes only from the migrations, never from the ORM, in the tests too.

**Safe by default**

- **No public writes.** Only librarians and admins change the catalog. No setting turns this
  off, so a forgotten setting cannot open the catalog to everybody. `JWT_SECRET` has no
  default value: without it the server does not start.
- **Tokens that can be ended.** A token holds the user id and the session version of the
  account, and no role. The server reads the account on every request (one query by primary
  key), so a new role takes effect at once. A sign-out, a change of the password and a reset
  raise the version, and every earlier token and cookie stops working. This needs no table of
  sessions. The price: a sign-out ends all sign-ins of the account, in every browser.
- **A limit that parallel requests cannot get around.** An attempt takes its place before the
  password is checked. Sign-in allows 5 failures for one email from one address and 100 from
  one address in 15 minutes. The second limit is high on purpose: a whole class behind one
  router has one address.
- **The first admin.** Registration does not confirm the email, so a stranger can own the
  account of `ADMIN_EMAIL` before it is set. Therefore an existing account becomes admin only
  if `ADMIN_PASSWORD` is its password. If only `ADMIN_EMAIL` is set, the account becomes admin
  without this check, and the log names it.
- **Strict pages.** The `Content-Security-Policy` of the pages allows no inline script and
  nothing from other sites. Forms need no CSRF tokens: Go's `http.CrossOriginProtection`
  refuses cross-site requests by their `Sec-Fetch-Site` and `Origin` headers.
- **No emails or searches in the server log.** The SQL log shows the queries without the
  values. The request log leaves out the query string, because it can hold both.
- **A book on loan cannot be deleted.** The loan is the only record of who has the copy, so a
  database trigger refuses the delete (`409`). When every copy is back, the book is deleted
  together with its loan history. To keep the history, set the status to `archived`.

## Known limitations

- **A lost copy.** A loan can only be closed as returned, and then the lost copy counts as
  available again. The status of a copy cannot be changed after its creation; this needs SQL.
- **Typing errors in the catalog.** A category cannot be renamed, and a category or an author
  cannot be deleted. The book form creates a category or an author with a new name at once,
  so a typing error stays.
- Loans, roles and password resets have no web pages; they work through the API.
- If two people edit one book at the same time, the later save replaces the earlier one
  without a message.
- The book form takes the names of the authors, one on each line. If two authors have the
  same name, a new book gets the one that was added first; the API takes author ids.
- The server does not force the change of a temporary password. It works until the user
  changes it, and the admin knows it.
- The counters of the limits are in memory: a restart resets them, and several instances do
  not share them. More than one instance needs a shared store, for example Redis.
- The registration answer shows whether an email is taken; hiding it needs email
  confirmation.
- Price is a `NUMERIC(10,2)` column but a `float64` in Go, rounded to cents.

## License

MIT, see [LICENSE](LICENSE).
