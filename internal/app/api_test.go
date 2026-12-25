package app_test

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"libratrack/internal/auth"
	"libratrack/internal/model"
)

// ids returns the ids in a list as text. An empty list must be [] and not null: a client
// reads its length.
func (p product) ids(token, path string) string {
	p.t.Helper()
	var rows []struct{ ID int }
	p.want(200, token, "GET", path, "", &rows)
	if rows == nil {
		return "null"
	}
	return strings.NewReplacer("{", "", "}", "").Replace(fmt.Sprint(rows)) // [{1} {2}] without the braces
}

// accents returns a text of count characters and twice as many bytes. The limits count
// characters, as VARCHAR does.
func accents(count int) string { return strings.Repeat("\u00e9", count) }

// bookWith returns a valid body for /books with another value of one field.
func bookWith(field string, value any) string {
	book := map[string]any{"title": "Dune", "isbn": "dune", "category_id": 1, "author_ids": []int{1}}
	book[field] = value
	body, _ := json.Marshal(book)
	return string(body)
}

// A book comes back as it was sent, with the names of its category and authors, and with
// each author once. PUT replaces every field: one that is left out gets its default.
func TestAPIStoresWholeBooks(t *testing.T) {
	p, librarian := newLibrary(t, 2)
	title, isbn := accents(255), accents(64)
	for _, step := range []struct{ method, path, body, want string }{
		{"POST", "/books", `{"title":" ` + title + ` ","isbn":" ` + isbn + ` ","category_id":1,"author_ids":[2,1,2],
			"published_year":9999,"description":"Sand.","status":"archived","price":99999999.99}`,
			`{"id":3,"title":"` + title + `","isbn":"` + isbn + `","category_id":1,"category":{"id":1,"name":"Fiction"},` +
				`"authors":[{"id":1,"full_name":"Author 001"},{"id":2,"full_name":"Author 002"}],` +
				`"published_year":9999,"description":"Sand.","status":"archived","price":99999999.99,`},
		{"PUT", "/books/3", `{"title":"Dune","isbn":"dune","category_id":1,"author_ids":[2]}`,
			`{"id":3,"title":"Dune","isbn":"dune","category_id":1,"category":{"id":1,"name":"Fiction"},` +
				`"authors":[{"id":2,"full_name":"Author 002"}],"published_year":null,"description":null,"status":"available","price":null,`},
		{"PUT", "/books/3", bookWith("status", ""), `"status":"available"`},
	} {
		answer := p.send(librarian, step.method, "/api/v1"+step.path, step.body).Body.String()
		stored := p.send("", "GET", "/api/v1/books/3", "").Body.String()
		if answer != stored || !strings.Contains(stored, step.want) {
			t.Errorf("%s %s\nanswer %s\nstored %s\nwant   %s", step.method, step.body, answer, stored, step.want)
		}
	}
}

// A refused book changes nothing, also when the database refuses it in the middle of the
// transaction.
func TestAPIRefusesInvalidBooks(t *testing.T) {
	p, librarian := newLibrary(t, 2)
	before := p.send("", "GET", "/api/v1/books", "").Body.String()

	refused := func(status int, code, word, field string, values ...any) {
		for _, value := range values {
			body := bookWith(field, value)
			p.refuses(librarian, status, code, request{"POST", "/books", body, word}, request{"PUT", "/books/1", body, word})
		}
	}
	refused(422, "validation_error", "title", "title", nil, " ", accents(256), "a\x00b")
	refused(422, "validation_error", "isbn", "isbn", nil, " ", accents(65))
	refused(422, "validation_error", "category", "category_id", nil, 0)
	refused(422, "validation_error", "author", "author_ids", nil, []int{}, []int{2, 0}, slices.Repeat([]int{1}, 40_000)) // PostgreSQL takes 65535 values in a query
	refused(422, "validation_error", "status", "status", "lost")
	refused(422, "validation_error", "price", "price", -1, 1e8)
	refused(422, "validation_error", "year", "published_year", 0, 10000)
	refused(422, "validation_error", "description", "description", "a\x00b")
	refused(422, "validation_error", "body", "price", "ten")
	refused(422, "validation_error", "body", "description", strings.Repeat("x", 2<<20)) // the server reads 1 MB
	refused(422, "invalid_reference", "category", "category_id", 99, -1)
	refused(422, "invalid_reference", "author", "author_ids", []int{2, 99}, []int{2, -1})
	refused(409, "conflict", "isbn", "isbn", "Book 002")

	if after := p.send("", "GET", "/api/v1/books", "").Body.String(); after != before {
		t.Errorf("a refused book changed the list\nfrom %s\nto   %s", before, after)
	}
}

// A page after the last one is an empty list, also when its offset does not fit an int.
func TestAPILists(t *testing.T) {
	p, librarian := newLibrary(t, 0)
	for _, path := range []string{"/books", "/authors", "/categories", "/loans", "/me/loans"} {
		if body := p.send(librarian, "GET", "/api/v1"+path, "").Body.String(); !strings.Contains(body, "[]") {
			t.Errorf("%s without rows: got %s, want []", path, body)
		}
	}
	p.want(201, librarian, "POST", "/categories", `{"name":"Drama"}`, nil) // the first one, so its id is 1
	for i := 1; i <= 12; i++ {
		p.addBook(fmt.Sprintf("Book %d", i), "Author")
	}
	p.want(200, librarian, "PUT", "/books/5", bookWith("isbn", "5"), nil)
	p.want(200, librarian, "PUT", "/books/11", bookWith("isbn", "11"), nil)

	for path, want := range map[string]string{
		"/books/1/copies":       "[]",
		"/books":                "[1 2 3 4 5 6 7 8 9 10]",
		"/books?page=2&limit=5": "[6 7 8 9 10]",
		"/books?page=99999999999999999999&limit=100": "[]",
		"/books?category_id=1":                       "[5 11]",
		"/books?category_id=1&page=2&limit=1":        "[11]",
		"/books?category_id=99":                      "[]",
	} {
		if got := p.ids("", path); got != want {
			t.Errorf("%s: got %s, want %s", path, got, want)
		}
	}
	p.refuses("", 400, "invalid_pagination", request{"GET", "/books?page=0", "", "page"}, request{"GET", "/books?limit=x", "", "limit"})
	p.refuses("", 400, "validation_error", request{"GET", "/books?category_id=0", "", "category_id"}, request{"GET", "/books?category_id=x", "", "category_id"})
}

// The id is checked before the body, so errors of the body do not hide a wrong address.
func TestAPIAddressesNeedAKnownID(t *testing.T) {
	p, _ := newLibrary(t, 1)
	_, admin := p.account("admin@example.com", model.RoleAdmin)
	for _, route := range []request{
		{"GET", "/books/ID", "", "book"},
		{"PUT", "/books/ID", bookWith("title", "Dune"), "book"},
		{"DELETE", "/books/ID", "", "book"},
		{"GET", "/books/ID/copies", "", "book"},
		{"POST", "/books/ID/copies", `{"inventory_no":"INV-1"}`, "book"},
		{"GET", "/books/ID/availability", "", "book"},
		{"GET", "/categories/ID", "", "category"},
		{"GET", "/authors/ID", "", "author"},
		{"POST", "/loans/ID/return", "", "loan"},
		{"PUT", "/users/ID/role", `{"role":"reader"}`, "user"},
	} {
		at := func(id string) string { return strings.Replace(route.path, "ID", id, 1) }
		p.refuses(admin, 404, "not_found", request{route.method, at("99"), route.body, route.word})
		p.refuses(admin, 400, "invalid_id", request{route.method, at("x"), "{", "id"})
	}
}

func TestAPIChecksAuthorsCategoriesAndCopies(t *testing.T) {
	p, librarian := newLibrary(t, 1)
	name, number := accents(255), accents(100)
	for _, tt := range []struct{ path, body, want string }{
		{"/authors", `{"full_name":" ` + name + ` ","bio":"Poet."}`, `"full_name":"` + name + `","bio":"Poet."`},
		{"/authors", `{"full_name":"Author 001","bio":" "}`, `"full_name":"Author 001","bio":null`}, // two people can share a name
		{"/categories", `{"name":" ` + name + ` "}`, `"name":"` + name + `"`},
		{"/books/1/copies", `{"inventory_no":" ` + number + ` "}`, `"inventory_no":"` + number + `","status":"available"`},
		{"/books/1/copies", `{"inventory_no":"INV-2","status":"lost"}`, `"inventory_no":"INV-2","status":"lost"`},
	} {
		if res := p.send(librarian, "POST", "/api/v1"+tt.path, tt.body); res.Code != 201 || !strings.Contains(res.Body.String(), tt.want) {
			t.Errorf("%s %s\ngot %d %s, want 201 with %s", tt.path, tt.body, res.Code, res.Body.String(), tt.want)
		}
	}
	p.refuses(librarian, 422, "validation_error",
		request{"POST", "/authors", `{"bio":"Poet."}`, "name"}, request{"POST", "/authors", `{"full_name":"` + name + `x"}`, "name"},
		request{"POST", "/authors", `{"full_name":"Homer","bio":"a\u0000b"}`, "bio"},
		request{"POST", "/categories", `{"name":" "}`, "name"}, request{"POST", "/categories", `{"name":"` + name + `x"}`, "name"},
		request{"POST", "/books/1/copies", `{"status":"available"}`, "inventory"},
		request{"POST", "/books/1/copies", `{"inventory_no":"` + number + `x"}`, "inventory"},
		request{"POST", "/books/1/copies", `{"inventory_no":"INV-3","status":"broken"}`, "status"})
	p.refuses(librarian, 409, "conflict",
		request{"POST", "/categories", `{"name":"FICTION"}`, "category"},
		request{"POST", "/books/1/copies", `{"inventory_no":"INV-2"}`, "inventory"})
	if got := p.ids("", "/authors") + p.ids("", "/categories") + p.ids("", "/books/1/copies"); got != "[1 2 3][1 2][1 2]" {
		t.Errorf("a refused request stored a row: %s", got)
	}
	const want = `{"book_id":1,"total_copies":2,"available_copies":1}`
	if got := p.send("", "GET", "/api/v1/books/1/availability", "").Body.String(); got != want {
		t.Errorf("availability: got %s, want %s", got, want)
	}
}

func TestAPIChecksLoans(t *testing.T) {
	p, librarian := newLibrary(t, 1)
	readerID, _ := p.account("reader@example.com", model.RoleReader)
	p.account("other@example.com", model.RoleReader)
	for i, status := range []string{"available", "available", "available", "available", "lost"} {
		p.want(201, librarian, "POST", "/books/1/copies", fmt.Sprintf(`{"inventory_no":"INV-%d","status":%q}`, i+1, status), nil)
	}
	copyID := 0
	for dueDays, want := range map[string]float64{"null": 14, "1": 1, "90": 90} { // null means not given
		copyID++
		var loan model.Loan
		p.want(201, librarian, "POST", "/loans", fmt.Sprintf(`{"copy_id":%d,"user_email":"reader@example.com","due_days":%s}`, copyID, dueDays), &loan)
		if days := time.Until(loan.DueAt).Hours() / 24; days > want || days < want-0.01 {
			t.Errorf("due_days %s: lent for %.2f days, want %.0f", dueDays, days, want)
		}
	}
	p.want(200, librarian, "POST", "/loans/2/return", "", nil)
	p.want(201, librarian, "POST", "/loans", `{"copy_id":2,"user_email":"other@example.com"}`, nil)

	for query, want := range map[string]string{
		"":                                 "[1 2 3 4]",
		"?page=2&limit=1":                  "[2]",
		"?page=99999999999999999999":       "[]",
		"?active=true":                     "[1 3 4]",
		"?active=false":                    "[2]",
		"?inventory_no=%20INV-2":           "[2 4]",
		"?inventory_no=INV-2&active=true":  "[4]",
		"?inventory_no=INV":                "[]",
		"?user_email=%20Other@Example.com": "[4]",
	} {
		if got := p.ids(librarian, "/loans"+query); got != want {
			t.Errorf("/loans%s: got %s, want %s", query, got, want)
		}
	}
	// A blank filter is an error: a client that lost the inventory number must not get, and
	// then close, the loan of another copy.
	p.refuses(librarian, 400, "validation_error",
		request{"GET", "/loans?active=", "", "active"}, request{"GET", "/loans?active=maybe", "", "active"},
		request{"GET", "/loans?inventory_no=", "", "inventory"}, request{"GET", "/loans?inventory_no=%00", "", "inventory"},
		request{"GET", "/loans?user_email=", "", "email"}, request{"GET", "/loans?user_email=other", "", "email"})
	p.refuses(librarian, 400, "invalid_pagination", request{"GET", "/loans?page=0", "", "page"})

	p.refuses(librarian, 422, "validation_error",
		request{"POST", "/loans", `{"user_email":"reader@example.com"}`, "copy"},
		request{"POST", "/loans", `{"copy_id":0,"user_email":"reader@example.com"}`, "copy"},
		request{"POST", "/loans", `{"copy_id":4}`, "email"},
		request{"POST", "/loans", `{"copy_id":4,"user_email":"reader"}`, "email"},
		request{"POST", "/loans", `{"copy_id":4,"user_email":"reader@example.com","due_days":0}`, "due_days"},
		request{"POST", "/loans", `{"copy_id":4,"user_email":"reader@example.com","due_days":91}`, "due_days"},
		request{"POST", "/loans", fmt.Sprintf(`{"copy_id":4,"user_id":%d}`, readerID), "email"})
	p.refuses(librarian, 422, "invalid_reference",
		request{"POST", "/loans", `{"copy_id":99,"user_email":"reader@example.com"}`, "copy"},
		request{"POST", "/loans", `{"copy_id":4,"user_email":"nobody@example.com"}`, "user"})
	p.refuses(librarian, 409, "conflict", request{"POST", "/loans", `{"copy_id":5,"user_email":"other@example.com"}`, "not available"})
	if got := p.ids(librarian, "/loans"); got != "[1 2 3 4]" {
		t.Errorf("a refused request changed the loans: %s", got)
	}
}

// credentials is the body of a registration and of a sign-in.
func credentials(email, password string) string {
	return fmt.Sprintf(`{"email":%q,"password":%q}`, email, password)
}

// A client cannot choose its role, and no answer shows the password or its hash.
func TestAPIAccounts(t *testing.T) {
	p := newProduct(t)
	adminID, admin := p.account("admin@example.com", model.RoleAdmin)
	role := func(id int) string { return fmt.Sprintf("/users/%d/role", id) }
	for _, tt := range []struct {
		status                          int
		token, method, path, body, role string
	}{
		{201, "", "POST", "/auth/register", `{"email":" New@Example.com ","password":"new-password-1","role":"admin"}`, "reader"},
		{200, "", "POST", "/auth/login", credentials("new@example.com", "new-password-1"), "reader"},
		{200, admin, "GET", "/users", "", "reader"},
		{200, admin, "PUT", role(adminID + 1), `{"role":" Librarian "}`, "librarian"},
	} {
		res := p.send(tt.token, tt.method, "/api/v1"+tt.path, tt.body)
		body, want := res.Body.String(), `"email":"new@example.com","role":"`+tt.role+`"`
		if res.Code != tt.status || !strings.Contains(body, want) || strings.Contains(body, "password") || strings.Contains(body, "$2a$") {
			t.Errorf("%s: got %d %s, want %d with %s and no password", tt.path, res.Code, body, tt.status, want)
		}
	}
	var signedIn struct{ Token string }
	p.want(200, "", "POST", "/auth/login", credentials("new@example.com", "new-password-1"), &signedIn)
	if got := lifetime(t, signedIn.Token); got != 24*time.Hour {
		t.Errorf("the token is valid for %v, want 24 hours", got)
	}
	p.refuses("", 422, "validation_error", request{"POST", "/auth/register", "email=a@example.com", "body"}) // TestRegisterShowsFormErrors has the others
	p.refuses(admin, 422, "validation_error", request{"PUT", role(adminID), `{"role":"boss"}`, "role"}, request{"PUT", role(adminID), `{}`, "role"})
}

func TestAPISignInIsLimited(t *testing.T) {
	p := newProduct(t)
	p.account("ann@example.com", model.RoleReader)
	p.account("bob@example.com", model.RoleReader)
	// The answer is always the same, so it does not tell which emails have an account.
	for _, body := range []string{
		credentials("nobody@example.com", password), credentials("not-an-email", password),
		credentials("bob@example.com", "wrong password"), `{"email":"bob@example.com"}`, "email=bob@example.com",
	} {
		const want = `{"error":{"code":"unauthorized","message":"invalid email or password"}}`
		if res := p.send("", "POST", "/api/v1/auth/login", body); res.Code != 401 || res.Body.String() != want {
			t.Errorf("%s: got %d %s, want 401 %s", body, res.Code, res.Body.String(), want)
		}
	}

	guess := func(count int) {
		for range count {
			p.want(401, "", "POST", "/auth/login", credentials("ann@example.com", "wrong password"), nil)
		}
	}
	guess(auth.SignInFailuresPerAccount - 1)
	p.want(200, "", "POST", "/auth/login", credentials("ann@example.com", password), nil) // the count starts again
	guess(auth.SignInFailuresPerAccount - 1)
	session(t, p.submit("", "/login", loginForm("ann@example.com", password, "")), "/books") // and after the form too
	guess(auth.SignInFailuresPerAccount - 1)
	p.want(401, "", "POST", "/auth/login", `{"email":"ann@example.com"}`, nil) // a sign-in without a password counts too
	// Now the server does not check even the right password.
	p.refuses("", 429, "too_many_requests", request{"POST", "/auth/login", credentials("ann@example.com", password), "too many sign-in attempts from your network. try again in 15 min"})
	wait := p.send("", "POST", "/api/v1/auth/login", credentials("ann@example.com", password)).Header().Get("Retry-After")
	if seconds, err := strconv.Atoi(wait); err != nil || seconds <= 14*60 || seconds > 15*60 {
		t.Errorf("Retry-After = %q, want the seconds of about 15 minutes", wait)
	}
	p.want(200, "", "POST", "/auth/login", credentials("bob@example.com", password), nil)
}

// A taken email counts: it costs a hash and tells that the account exists. A typo does
// not, so a visitor can correct it, also when the limit is used up.
func TestAPIRegistrationIsLimited(t *testing.T) {
	p := newProduct(t)
	p.account("ann@example.com", model.RoleReader)
	typos := []request{
		{"POST", "/auth/register", credentials("not-an-email", password), "email"},
		{"POST", "/auth/register", credentials("typo@example.com", "short"), "password"},
	}
	for range auth.RegistrationsPerAddress {
		p.refuses("", 422, "validation_error", typos...)
	}
	taken := together(auth.RegistrationsPerAddress, func(i int) *httptest.ResponseRecorder {
		if i%2 == 0 {
			return p.submit("", "/register", registrationForm("ann@example.com", password, password, ""))
		}
		return p.send("", "POST", "/api/v1/auth/register", credentials("ann@example.com", password))
	})
	if taken[409] != auth.RegistrationsPerAddress {
		t.Fatalf("status codes %v, want 409 for every taken email", taken)
	}
	p.refuses("", 429, "too_many_requests", request{"POST", "/auth/register", credentials("new@example.com", password), "too many registration attempts from your network. try again in 60 min"})
	p.refuses("", 422, "validation_error", typos...)
	p.want(401, "", "POST", "/auth/login", credentials("new@example.com", password), nil) // there is no such account
}

// When the database fails, the answer is a 500 without the SQL error.
func TestAPIHidesDatabaseErrors(t *testing.T) {
	p, librarian := newLibrary(t, 1)
	run := func(sql string) {
		if err := p.db.Exec(sql).Error; err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	fails := func(token, method, path, body string) {
		const want = `{"error":{"code":"internal_server_error","message":"internal server error"}}`
		if res := p.send(token, method, path, body); res.Code != 500 || res.Body.String() != want {
			t.Errorf("%s %s: got %d %s, want 500 without details", method, path, res.Code, res.Body.String())
		}
	}

	// Go cannot read this date, so only the queries that find the account of the librarian fail.
	_, admin := p.account("admin@example.com", model.RoleAdmin)
	run("UPDATE users SET created_at = 'infinity' WHERE email = 'librarian@example.com'")
	fails(admin, "GET", "/api/v1/users", "")
	fails(admin, "POST", "/api/v1/loans", `{"copy_id":1,"user_email":"librarian@example.com"}`)
	run("UPDATE users SET created_at = NOW()")

	run("DROP TABLE books, authors, categories, copies, loans CASCADE")
	const body = `{"title":"Dune","isbn":"dune","category_id":1,"author_ids":[1],"full_name":"Homer","name":"Poems",
		"inventory_no":"INV-1","copy_id":1,"user_email":"librarian@example.com"}` // it fits every route
	for _, route := range p.router.(*gin.Engine).Routes() {
		path, isAPI := strings.CutPrefix(route.Path, "/api/v1")
		if isAPI && !strings.HasPrefix(path, "/auth/") && !strings.HasPrefix(path, "/users") {
			fails(librarian, route.Method, strings.Replace(route.Path, ":id", "1", 1), body)
		}
	}

	// Such a failure says nothing about the password, so it must not lock the account.
	run("ALTER TABLE users RENAME TO moved")
	for range 2 * auth.SignInFailuresPerAccount {
		fails("", "POST", "/api/v1/auth/login", credentials("librarian@example.com", password))
	}
	fails("", "POST", "/api/v1/auth/register", credentials("new@example.com", password))
	fails(librarian, "GET", "/api/v1/me/loans", "")
	run("ALTER TABLE moved RENAME TO users")
	p.want(200, "", "POST", "/auth/login", credentials("librarian@example.com", password), nil)
}
