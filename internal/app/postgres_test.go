package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"libratrack/internal/app"
	"libratrack/internal/auth"
	"libratrack/internal/model"
	"libratrack/internal/repository"
	"libratrack/internal/testdb"
)

// product is the server on a database schema of its own. These tests check routes,
// access rules, handlers and SQL together; the tests of each layer use stubs.
type product struct {
	t      *testing.T
	db     *gorm.DB
	router http.Handler
}

func newProduct(t *testing.T) product {
	t.Helper()
	db := testdb.Schema(t)
	t.Setenv("JWT_SECRET", "app-test-secret-0123456789abcdef")
	return product{t: t, db: db, router: app.NewRouterWithDB(db, app.WithAuthForWrites(true))}
}

// account creates an account with the role and returns its id and a token.
func (p product) account(email, role string) (int, string) {
	p.t.Helper()
	user := model.User{Email: email, Role: role}
	if err := repository.NewUserRepository(p.db).Create(context.Background(), &user); err != nil {
		p.t.Fatalf("create %s: %v", email, err)
	}
	token, err := auth.GenerateToken(user.ID, user.Role, time.Hour)
	if err != nil {
		p.t.Fatalf("token for %s: %v", email, err)
	}
	return user.ID, token
}

// send makes a request; an empty token means no Authorization header.
func (p product) send(token, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res := httptest.NewRecorder()
	p.router.ServeHTTP(res, req)
	return res
}

// want makes a request to /api/v1, checks the status and decodes the answer into out.
func (p product) want(status int, token, method, path, body string, out any) {
	p.t.Helper()
	res := p.send(token, method, "/api/v1"+path, body)
	if res.Code != status {
		p.t.Fatalf("%s %s: status %d, want %d; body %s", method, path, res.Code, status, res.Body.String())
	}
	if out != nil {
		if err := json.Unmarshal(res.Body.Bytes(), out); err != nil {
			p.t.Fatalf("%s %s: decode %s: %v", method, path, res.Body.String(), err)
		}
	}
}

// signIn creates an account with the role, signs in with the web form and returns the
// session cookie.
func (p product) signIn(email, role string) *http.Cookie {
	p.t.Helper()
	const password = "correct horse battery"
	hash, err := auth.HashPassword(password)
	if err != nil {
		p.t.Fatalf("hash password: %v", err)
	}
	user := model.User{Email: email, Role: role, PasswordHash: hash}
	if err := repository.NewUserRepository(p.db).Create(context.Background(), &user); err != nil {
		p.t.Fatalf("create %s: %v", email, err)
	}
	res := p.submit(nil, "/login", url.Values{"email": {email}, "password": {password}})
	cookies := res.Result().Cookies()
	if res.Code != http.StatusSeeOther || len(cookies) != 1 {
		p.t.Fatalf("sign in as %s: status %d, cookies %v", email, res.Code, cookies)
	}
	return cookies[0]
}

// open requests a page as a browser does; a nil session is a visitor.
func (p product) open(session *http.Cookie, path string) *httptest.ResponseRecorder {
	return p.browse(session, httptest.NewRequest(http.MethodGet, path, nil))
}

// submit posts a web form.
func (p product) submit(session *http.Cookie, path string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return p.browse(session, req)
}

func (p product) browse(session *http.Cookie, req *http.Request) *httptest.ResponseRecorder {
	if session != nil {
		req.AddCookie(session)
	}
	res := httptest.NewRecorder()
	p.router.ServeHTTP(res, req)
	return res
}

// The lowest right that a route needs. A role also has the rights of the roles above it.
const (
	byAnyone = iota
	byReader
	byLibrarian
	byAdmin
)

func TestPostgresAPI_Access(t *testing.T) {
	access := map[string]int{
		"POST /api/v1/auth/register":         byAnyone,
		"POST /api/v1/auth/login":            byAnyone,
		"GET /api/v1/books":                  byAnyone,
		"GET /api/v1/books/:id":              byAnyone,
		"GET /api/v1/books/:id/copies":       byAnyone,
		"GET /api/v1/books/:id/availability": byAnyone,
		"GET /api/v1/categories":             byAnyone,
		"GET /api/v1/categories/:id":         byAnyone,
		"GET /api/v1/authors":                byAnyone,
		"GET /api/v1/authors/:id":            byAnyone,
		"GET /api/v1/me/loans":               byReader,
		"GET /api/v1/loans":                  byLibrarian,
		"POST /api/v1/loans":                 byLibrarian,
		"POST /api/v1/loans/:id/return":      byLibrarian,
		"GET /api/v1/users":                  byAdmin,
		"PUT /api/v1/users/:id/role":         byAdmin,
	}
	catalogWrites := []string{
		"POST /api/v1/books", "PUT /api/v1/books/:id", "DELETE /api/v1/books/:id",
		"POST /api/v1/books/:id/copies", "POST /api/v1/categories", "POST /api/v1/authors",
	}

	p := newProduct(t)
	var tokens [byAdmin + 1]string // a visitor has no token
	_, tokens[byReader] = p.account("reader@example.com", model.RoleReader)
	_, tokens[byLibrarian] = p.account("librarian@example.com", model.RoleLibrarian)
	_, tokens[byAdmin] = p.account("admin@example.com", model.RoleAdmin)

	for _, protected := range []bool{true, false} {
		for _, route := range catalogWrites {
			access[route] = byAnyone
			if protected {
				access[route] = byLibrarian
			}
		}
		router := app.NewRouterWithDB(p.db, app.WithAuthForWrites(protected)).(*gin.Engine)
		p.router = router
		seen := 0
		for _, route := range router.Routes() {
			if !strings.HasPrefix(route.Path, "/api/v1/") {
				continue
			}
			seen++
			name := route.Method + " " + route.Path
			lowest, listed := access[name]
			if !listed {
				t.Errorf("%s is not in the table: decide who may call it", name)
				continue
			}
			// The id does not exist and the body is empty, so no request changes anything.
			path := strings.Replace(route.Path, ":id", "999999", 1)
			var status [byAdmin + 1]int
			for level, token := range tokens {
				status[level] = p.send(token, route.Method, path, "").Code
			}
			for level, got := range status {
				var ok bool
				switch {
				case lowest == byAnyone:
					ok = got == status[byAdmin] // the same for all; a sign-in without a body is 401
				case level == byAnyone:
					ok = got == http.StatusUnauthorized
				case level < lowest:
					ok = got == http.StatusForbidden
				default:
					ok = got != http.StatusUnauthorized && got != http.StatusForbidden
				}
				if !ok {
					t.Errorf("%s (protection %v): %v for a visitor, a reader, a librarian and an admin", name, protected, status)
					break
				}
			}
		}
		if seen != len(access) {
			t.Errorf("the router has %d API routes, the table has %d", seen, len(access))
		}
	}
}

// loanRow is the part of a loan that the tests read.
type loanRow struct {
	ID          int     `json:"id"`
	CopyID      int     `json:"copy_id"`
	UserID      int     `json:"user_id"`
	ReturnedAt  *string `json:"returned_at"`
	InventoryNo string  `json:"inventory_no"`
	BookTitle   string  `json:"book_title"`
	UserEmail   string  `json:"user_email"`
}

// A librarian uses every write route of the catalog and lends a copy with no other help
// than the reader's email and the number on the copy.
func TestPostgresAPI_LoanCycle(t *testing.T) {
	p := newProduct(t)
	_, staff := p.account("staff@example.com", model.RoleLibrarian)
	readerID, reader := p.account("reader@example.com", model.RoleReader)

	var category, author, book, item struct{ ID int }
	p.want(201, staff, "POST", "/categories", `{"name":"Loan cycle"}`, &category)
	p.want(201, staff, "POST", "/authors", `{"full_name":"Loan Cycle Author"}`, &author)
	fields := fmt.Sprintf(`"isbn":"loan-cycle","category_id":%d,"author_ids":[%d]}`, category.ID, author.ID)
	p.want(201, staff, "POST", "/books", `{"title":"Draft",`+fields, &book)
	bookPath := fmt.Sprintf("/books/%d", book.ID)
	p.want(200, staff, "PUT", bookPath, `{"title":"The Loan Cycle",`+fields, nil)
	p.want(201, staff, "POST", bookPath+"/copies", `{"inventory_no":"CYCLE-1"}`, &item)

	lend := fmt.Sprintf(`{"copy_id":%d,"user_email":" Reader@Example.com "}`, item.ID)
	var loan loanRow
	p.want(201, staff, "POST", "/loans", lend, &loan)
	if loan.UserID != readerID || loan.CopyID != item.ID || loan.ReturnedAt != nil {
		t.Fatalf("the new loan is %+v, want copy %d for user %d", loan, item.ID, readerID)
	}
	p.want(409, staff, "POST", "/loans", lend, nil)
	p.want(409, staff, "DELETE", bookPath, "", nil)
	var availability struct {
		Available int `json:"available_copies"`
	}
	p.want(200, "", "GET", bookPath+"/availability", "", &availability)
	if availability.Available != 0 {
		t.Fatalf("%d copies are available, want 0", availability.Available)
	}

	var mine struct{ Loans []loanRow }
	p.want(200, reader, "GET", "/me/loans", "", &mine)
	if len(mine.Loans) != 1 || mine.Loans[0].ID != loan.ID {
		t.Fatalf("the reader sees %+v, want loan %d", mine.Loans, loan.ID)
	}

	var active []loanRow
	p.want(200, staff, "GET", "/loans?active=true&inventory_no=CYCLE-1", "", &active)
	want := loanRow{
		ID: loan.ID, CopyID: item.ID, UserID: readerID,
		InventoryNo: "CYCLE-1", BookTitle: "The Loan Cycle", UserEmail: "reader@example.com",
	}
	if len(active) != 1 || active[0] != want {
		t.Fatalf("active loans of the copy: %+v, want only %+v", active, want)
	}
	back := fmt.Sprintf("/loans/%d/return", active[0].ID)
	p.want(200, staff, "POST", back, "", nil)
	p.want(409, staff, "POST", back, "", nil)

	p.want(200, staff, "GET", "/loans?active=true&inventory_no=CYCLE-1", "", &active)
	var history []loanRow
	p.want(200, staff, "GET", "/loans?user_email=reader@example.com", "", &history)
	if len(active) != 0 || len(history) != 1 || history[0].ReturnedAt == nil {
		t.Fatalf("after the return: active %+v, history %+v", active, history)
	}
	p.want(204, staff, "DELETE", bookPath, "", nil)
	p.want(200, staff, "GET", "/loans", "", &history)
	if len(history) != 0 {
		t.Fatalf("the loan history went away with the book, got %+v", history)
	}
}

// The role comes from the database, so the same token gains and loses rights at once.
func TestPostgresAPI_RoleChange(t *testing.T) {
	p := newProduct(t)
	adminID, admin := p.account("admin@example.com", model.RoleAdmin)
	credentials := `{"email":"new@example.com","password":"correct horse battery"}`
	var user struct{ ID int }
	p.want(201, "", "POST", "/auth/register", credentials, &user)
	var session struct{ Token string }
	p.want(200, "", "POST", "/auth/login", credentials, &session)
	role := func(id int) string { return fmt.Sprintf("/users/%d/role", id) }

	p.want(403, session.Token, "POST", "/categories", `{"name":"First"}`, nil)
	p.want(200, admin, "PUT", role(user.ID), `{"role":"librarian"}`, nil)
	p.want(201, session.Token, "POST", "/categories", `{"name":"First"}`, nil)
	p.want(403, session.Token, "PUT", role(user.ID), `{"role":"admin"}`, nil)
	p.want(200, admin, "PUT", role(user.ID), `{"role":"reader"}`, nil)
	p.want(403, session.Token, "POST", "/categories", `{"name":"Second"}`, nil)
	p.want(409, admin, "PUT", role(adminID), `{"role":"reader"}`, nil)
}
