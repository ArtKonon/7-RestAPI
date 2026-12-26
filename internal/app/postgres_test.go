package app_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"libratrack/internal/model"
)

// The lowest role that a route needs. Every role also has the rights of the ones before it.
const (
	byAnyone = iota
	byReader
	byLibrarian
	byAdmin
)

// Every route of the server is in the table, so a new route fails the test until somebody
// decides who may use it. The requests look like htmx requests: then a page answers a
// visitor with 401, as the API does, and not with a redirect to the sign-in form.
func TestAccessToEveryRoute(t *testing.T) {
	access := map[string]int{
		"GET /health":           byAnyone,
		"GET /swagger":          byAnyone,
		"GET /swagger/*file":    byAnyone,
		"GET /static/*filepath": byAnyone,

		"GET /":          byAnyone,
		"GET /clock":     byAnyone,
		"GET /books":     byAnyone,
		"GET /authors":   byAnyone,
		"GET /login":     byAnyone,
		"POST /login":    byAnyone,
		"POST /logout":   byAnyone,
		"GET /register":  byAnyone,
		"POST /register": byAnyone,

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

		"GET /account":            byReader,
		"POST /account":           byReader,
		"GET /api/v1/me/loans":    byReader,
		"PUT /api/v1/me/password": byReader,

		"GET /books/new":        byLibrarian,
		"GET /books/:id/edit":   byLibrarian,
		"GET /authors/:id/edit": byLibrarian,
		"POST /books":           byLibrarian,
		"POST /books/:id":       byLibrarian,
		"DELETE /books/:id":     byLibrarian,
		"POST /authors/:id":     byLibrarian,

		"POST /api/v1/books":            byLibrarian,
		"PUT /api/v1/books/:id":         byLibrarian,
		"DELETE /api/v1/books/:id":      byLibrarian,
		"POST /api/v1/books/:id/copies": byLibrarian,
		"POST /api/v1/categories":       byLibrarian,
		"POST /api/v1/authors":          byLibrarian,
		"GET /api/v1/loans":             byLibrarian,
		"POST /api/v1/loans":            byLibrarian,
		"POST /api/v1/loans/:id/return": byLibrarian,

		"GET /api/v1/users":                     byAdmin,
		"PUT /api/v1/users/:id/role":            byAdmin,
		"POST /api/v1/users/:id/reset-password": byAdmin,
	}

	p := newProduct(t)
	var tokens [byAdmin + 1]string // a visitor has no token
	_, tokens[byReader] = p.account("reader@example.com", model.RoleReader)
	_, tokens[byLibrarian] = p.account("librarian@example.com", model.RoleLibrarian)
	_, tokens[byAdmin] = p.account("admin@example.com", model.RoleAdmin)

	routes := p.router.(*gin.Engine).Routes()
	if len(routes) != len(access) {
		t.Errorf("the router has %d routes, the table has %d", len(routes), len(access))
	}
	for _, route := range routes {
		name := route.Method + " " + route.Path
		lowest, listed := access[name]
		if !listed {
			t.Errorf("%s is not in the table: decide who may use it", name)
			continue
		}
		// The id does not exist and the body is empty, so no request changes anything.
		path := strings.Replace(route.Path, ":id", "999999", 1)
		var status [byAdmin + 1]int
		for level, token := range tokens {
			req := httptest.NewRequest(route.Method, path, nil)
			req.Header.Set("HX-Request", "true")
			if token != "" {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			status[level] = p.browse(token, req).Code
		}
		p.exec("UPDATE users SET session_version = 0") // POST /logout ended the tokens, the next routes need them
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
				t.Errorf("%s: %v for a visitor, a reader, a librarian and an admin", name, status)
				break
			}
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

// A librarian uses every write route of the catalog, lends a copy by the email of the
// reader and finds the loan by the number on the copy.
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
	p.refuses(staff, 409, "conflict", request{"POST", "/loans", lend, "not available"}, request{"DELETE", bookPath, "", "on loan"})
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
	p.refuses(staff, 409, "conflict", request{"POST", back, "", "already returned"})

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

// The role comes from the database, so the same token gains and loses rights at once: in
// the API and on the pages.
func TestRoleIsReadOnEveryRequest(t *testing.T) {
	p := newProduct(t)
	adminID, admin := p.account("admin@example.com", model.RoleAdmin)
	credentials := `{"email":"new@example.com","password":"correct horse battery"}`
	var user struct{ ID int }
	p.want(201, "", "POST", "/auth/register", credentials, &user)
	var session struct{ Token string }
	p.want(200, "", "POST", "/auth/login", credentials, &session)
	role := func(id int) string { return fmt.Sprintf("/users/%d/role", id) }

	for _, step := range []struct {
		role      string
		api, page int
	}{{"", 403, 403}, {"librarian", 201, 200}, {"reader", 403, 403}} {
		if step.role != "" {
			p.want(200, admin, "PUT", role(user.ID), `{"role":"`+step.role+`"}`, nil)
		}
		p.want(step.api, session.Token, "POST", "/categories", `{"name":"New `+step.role+`"}`, nil)
		if page := p.open(session.Token, "/books/new"); page.Code != step.page {
			t.Fatalf("the book form for the role %q: status %d, want %d", step.role, page.Code, step.page)
		}
		p.want(403, session.Token, "PUT", role(user.ID), `{"role":"admin"}`, nil)
	}
	p.refuses(admin, 409, "conflict", request{"PUT", role(adminID), `{"role":"reader"}`, "last administrator"})
}
