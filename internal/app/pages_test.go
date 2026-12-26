package app_test

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"libratrack/internal/auth"
	"libratrack/internal/model"
)

// bookRow is the part of a book that the page tests read from the API.
type bookRow struct {
	Description *string
	Authors     []authorRow
}

// authorRow is the part of an author that the page tests read from the API.
type authorRow struct {
	ID       int
	FullName string `json:"full_name"`
	Bio      *string
}

func (b bookRow) authors() string {
	out := ""
	for _, author := range b.Authors {
		out += fmt.Sprintf("%d:%s;", author.ID, author.FullName)
	}
	return out
}

// bookForm is a filled book form. A browser sends the line breaks of the author field
// as CRLF.
func bookForm(title, isbn, authors string) url.Values {
	return url.Values{"title": {title}, "isbn": {isbn}, "author": {authors}, "category": {"Fiction"}}
}

// newLibrary is the product with count books and a librarian. Every book has its own
// author, so both lists have count rows and row n shows "Author n" in one cell.
func newLibrary(t *testing.T, count int) (p product, librarian string) {
	t.Helper()
	p = newEmptyProduct(t)
	_, librarian = p.account("librarian@example.com", model.RoleLibrarian)
	for i := 1; i <= count; i++ {
		p.addBook(fmt.Sprintf("Book %03d", i), fmt.Sprintf("Author %03d", i))
	}
	return p, librarian
}

// requestLog returns the request log. Call it before the router is created, because the
// router keeps the writer.
func requestLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var log bytes.Buffer
	previous := gin.DefaultWriter
	gin.DefaultWriter = &log
	t.Cleanup(func() { gin.DefaultWriter = previous })
	return &log
}

// catalog returns all books and authors with the time of their last change. Two equal texts
// mean that no request between them stored anything.
func (p product) catalog() string {
	return p.send("", "GET", "/api/v1/books", "").Body.String() + p.send("", "GET", "/api/v1/authors", "").Body.String()
}

// The visitor starts at / and follows every link. No link may be broken, and the links
// must lead to every page.
func TestLinksLeadToEveryPage(t *testing.T) {
	p, librarian := newLibrary(t, 1)
	link := regexp.MustCompile(`(?:href|src)="(/[^"#]*)`)
	for token, pages := range map[string][]string{
		"":        {"/books", "/authors", "/login", "/register", "/static/js/forms.js", "/static/css/styles.css"},
		librarian: {"/books", "/authors", "/books/new", "/books/1/edit", "/authors/1/edit", "/account"},
	} {
		opened := map[string]bool{}
		for links := []string{"/"}; len(links) > 0; links = links[1:] {
			if opened[links[0]] {
				continue
			}
			opened[links[0]] = true
			res := p.open(token, links[0])
			if res.Code != http.StatusOK {
				t.Errorf("a page has a link to %s, which answers %d", links[0], res.Code)
				continue // a redirect has a link too, and it could lead back here for ever
			}
			if strings.HasPrefix(res.Header().Get("Content-Type"), "text/html") {
				for _, match := range link.FindAllStringSubmatch(res.Body.String(), -1) {
					links = append(links, html.UnescapeString(match[1]))
				}
			}
		}
		for _, page := range pages {
			if !opened[page] {
				t.Errorf("no link leads to %s", page)
			}
		}
	}
}

// The other tests post handwritten fields to handwritten addresses. This one checks that
// the forms have the same ones and show the stored values.
func TestFormsSendWhatTheServerReads(t *testing.T) {
	p, librarian := newLibrary(t, 1)
	for _, form := range []struct{ token, path, heading, action, fields string }{
		{"", "/login?next=/authors", "Sign in", "/login", "email=&next=%2Fauthors&password="},
		{"", "/register?next=/authors", "Create account", "/register", "email=&next=%2Fauthors&password=&password_confirm="},
		{librarian, "/books/new", "Create book", "/books", "author=&category=&isbn=&price=&status=available&title="},
		{librarian, "/books/1/edit", "Edit book", "/books/1", "author=Author+001&category=Fiction&isbn=Book+001&price=&status=available&title=Book+001"},
		{librarian, "/authors/1/edit", "Edit author", "/authors/1", "bio=&name=Author+001"},
		{librarian, "/account", "Your account", "/account", "current_password=&password=&password_confirm="},
	} {
		page := p.open(form.token, form.path).Body.String()
		if fields := filled(page).Encode(); fields != form.fields {
			t.Errorf("%s: the form sends %s, want %s", form.path, fields, form.fields)
		}
		if !strings.Contains(page, "<h1>"+form.heading+"</h1>") || !strings.Contains(page, "<title>"+form.heading+"</title>") || strings.Contains(page, `role="alert"`) {
			t.Errorf("%s: want the heading and the title %q and no problem yet", form.path, form.heading)
		}
		// With GET the values, a password too, would be in the address.
		if !strings.Contains(page, `method="post" action="`+form.action+`"`) {
			t.Errorf("%s: the form must post to %s", form.path, form.action)
		}
		if strings.Count(page, `type="password"`) != strings.Count(form.fields, "password") {
			t.Errorf("%s: a password field shows what the user types", form.path)
		}
	}
}

// A comma is a normal part of an author name ("King, Stephen"): the form must not cut the
// name at it. The list joins the names with commas, so the API tells who they are.
func TestBookFormsSaveEveryField(t *testing.T) {
	p, librarian := newLibrary(t, 1)
	for i, path := range []string{"/books/1", "/books"} {
		id := i + 1
		isbn := fmt.Sprintf("978013419044%d", id)
		form := bookForm("The Go Programming Language", isbn, " Donovan, Alan\r\n\r\nKernighan, Brian \r\n")
		form.Set("category", "Programming")
		form.Set("status", "checked_out")
		form.Set("price", " 39.5 ")
		if res := p.submit(librarian, path, form); res.Code != http.StatusSeeOther {
			t.Fatalf("%s: status %d, want 303: %s", path, res.Code, res.Body.String())
		}

		row := "<td>The Go Programming Language</td><td>" + isbn + "</td><td>Donovan, Alan, Kernighan, Brian</td>" +
			"<td>Programming</td><td>Checked out</td><td>39.50</td>"
		if list := p.open("", "/books").Body.String(); !strings.Contains(list, row) {
			t.Errorf("%s: the list has no row %s: %s", path, row, list)
		}
		var book bookRow
		p.want(200, "", "GET", fmt.Sprintf("/books/%d", id), "", &book)
		if book.authors() != "2:Donovan, Alan;3:Kernighan, Brian;" || book.Description != nil {
			t.Errorf("%s: authors %s, description %v; want two authors and no description", path, book.authors(), book.Description)
		}
	}
}

// Saving the form without a change must not change the book: neither what the form shows
// nor what it does not show (the year and the description).
func TestSavingAnUnchangedFormKeepsTheBook(t *testing.T) {
	p, librarian := newLibrary(t, 0)
	p.addBook("Commas", "Orwell,George", "King, Stephen", "Strugatsky\nBrothers") // the API accepts a line break in a name
	p.want(200, librarian, "PUT", "/books/1", `{"title":"1984","isbn":"9780451524935","category_id":1,"author_ids":[1,2,3],
		"status":"checked_out","price":39.5,"published_year":1949,"description":"Classic dystopian novel."}`, nil)
	var before, after map[string]any
	p.want(200, "", "GET", "/books/1", "", &before)

	page := p.open(librarian, "/books/1/edit").Body.String()
	if !strings.Contains(page, `step="0.01"`) || !strings.Contains(page, ">Archived</option>") {
		t.Errorf("want a price with decimals and names for the statuses: %s", page)
	}
	form := filled(page)
	if res := p.submit(librarian, "/books/1", form); res.Code != http.StatusSeeOther {
		t.Fatalf("save %v: status %d, want 303: %s", form, res.Code, res.Body.String())
	}

	p.want(200, "", "GET", "/books/1", "", &after)
	delete(before, "updated_at")
	delete(after, "updated_at")
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("the form %v changed the book\nfrom %v\nto   %v", form, before, after)
	}
}

// A rejected form comes back with the error and the submitted text, and changes nothing.
func TestBookFormsRejectInvalidValuesAndKeepInput(t *testing.T) {
	p, librarian := newLibrary(t, 0)
	valid := bookForm("Dune", "9780441172719", "Frank Herbert")
	long := strings.Repeat("x", 256)
	tests := []struct {
		name, field, value, wantErr string
	}{
		{"missing title", "title", " ", "Title is required."},
		{"missing isbn", "isbn", "", "ISBN is required."},
		{"missing author", "author", " \r\n ", "Author is required."},
		{"missing category", "category", " ", "Category is required."},
		{"unknown status", "status", "lost", "Status must be"},
		{"negative price", "price", "-1", "Price must be"},
		{"price is a word", "price", "ten", "Price must be"},
		{"price is not a number", "price", "NaN", "Price must be"},
		{"long title", "title", long, "Title must be at most 255 characters long."},
		{"long isbn", "isbn", long[:65], "ISBN must be at most 64 characters long."},
		{"long name of the second author", "author", "Frank Herbert\r\n" + long, "Author must be at most 255 characters long."},
		{"long category", "category", long, "Category must be at most 255 characters long."},
		{"null character", "title", "Du\x00ne", "Title must not contain a null character."},
		{"invalid UTF-8", "category", "\xff", "Category must be valid UTF-8 text."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			form := maps.Clone(valid)
			form.Set(tt.field, tt.value)
			kept := `value="Dune"`
			if tt.field == "title" {
				kept = `value="9780441172719"`
			}

			res := p.submit(librarian, "/books", form)

			body := res.Body.String()
			if res.Code != http.StatusUnprocessableEntity || !strings.Contains(body, tt.wantErr) || !strings.Contains(body, kept) {
				t.Fatalf("status %d; want 422 with %q and %s in the form: %s", res.Code, tt.wantErr, kept, body)
			}
		})
	}
	if list := p.open("", "/books").Body.String(); !strings.Contains(list, "No books are available") {
		t.Fatalf("an invalid form must not create a book: %s", list)
	}

	saved := p.submit(librarian, "/books", valid)
	_, id, _ := strings.Cut(saved.Header().Get("Location"), "#book-row-")
	if saved.Code != http.StatusSeeOther || id == "" {
		t.Fatalf("the valid form: status %d, want 303 to the row of the book; %s", saved.Code, saved.Body.String())
	}
	again := p.submit(librarian, "/books", bookForm("Second Dune", "9780441172719", "Frank Herbert"))
	if body := again.Body.String(); again.Code != http.StatusConflict || !strings.Contains(body, "A book with this ISBN already exists.") || !strings.Contains(body, `value="Second Dune"`) {
		t.Fatalf("the same ISBN again: status %d, want 409 with the submitted form; %s", again.Code, body)
	}

	// The form of a stored book comes back for the same book, which stays as it was.
	changed := p.submit(librarian, "/books/"+id, bookForm(" ", "changed", "Frank Herbert"))
	if changed.Code != http.StatusUnprocessableEntity || !strings.Contains(changed.Body.String(), `action="/books/`+id+`"`) {
		t.Fatalf("no title: status %d, want 422 with the form of the book %s; %s", changed.Code, id, changed.Body.String())
	}
	if list := p.open("", "/books").Body.String(); !strings.Contains(list, "<td>Dune</td><td>9780441172719</td>") {
		t.Fatalf("an invalid form must not change the book: %s", list)
	}
}

// The database is the last line of defense: a value that only it rejects is a form
// error too.
func TestFormsShowValuesTheDatabaseRejects(t *testing.T) {
	p, librarian := newLibrary(t, 1)
	for _, rule := range []string{
		"ALTER TABLE books ADD CHECK (title <> 'Forbidden')",
		"ALTER TABLE authors ADD CHECK (full_name <> 'Forbidden')",
	} {
		p.exec(rule)
	}
	for name, res := range map[string]*httptest.ResponseRecorder{
		"book":   p.submit(librarian, "/books", bookForm("Forbidden", "1", "Author 001")),
		"author": p.submit(librarian, "/authors/1", url.Values{"name": {"Forbidden"}}),
	} {
		body := res.Body.String()
		if res.Code != http.StatusUnprocessableEntity || !strings.Contains(body, "cannot be stored") || !strings.Contains(body, `value="Forbidden"`) {
			t.Errorf("%s: status %d, want 422 with the submitted form: %s", name, res.Code, body)
		}
	}
}

// When the database fails, the user reads only that it did not work, and a form comes back
// with the typed values. The reason is in the request log.
func TestPagesHideDatabaseErrors(t *testing.T) {
	log := requestLog(t)
	p, librarian := newLibrary(t, 1)
	check := func(name string, res *httptest.ResponseRecorder, status int, wants ...string) {
		body := res.Body.String()
		for _, want := range wants {
			if res.Code != status || !strings.Contains(body, want) || strings.Contains(body, "SQLSTATE") {
				t.Errorf("%s: got %d, want %d with %q and without the SQL error: %s", name, res.Code, status, want, body)
			}
		}
		if !strings.Contains(log.String(), "SQLSTATE") {
			t.Errorf("%s: the request log does not say why it failed: %q", name, log.String())
		}
		log.Reset()
	}
	const failure = "The server could not complete the request. Try again."

	// The store can still read, but every save fails.
	p.exec(`CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RAISE ''broken''; END';
		CREATE TRIGGER refuse BEFORE INSERT OR UPDATE ON books EXECUTE FUNCTION refuse();
		CREATE TRIGGER refuse BEFORE INSERT OR UPDATE ON authors EXECUTE FUNCTION refuse();
		CREATE TRIGGER refuse BEFORE UPDATE ON users EXECUTE FUNCTION refuse()`)
	for path, form := range map[string]url.Values{
		"/books":     bookForm("Typed", "1", "Author 001"),
		"/books/1":   bookForm("Typed", "1", "Author 001"),
		"/authors/1": {"name": {"Typed"}},
	} {
		check("save "+path, p.submit(librarian, path, form), http.StatusInternalServerError, failure, `value="Typed"`)
	}
	check("save a password", p.submit(librarian, "/account", passwordForm(password, "another password", "another password")), http.StatusInternalServerError, failure, `action="/account"`)

	p.exec("DROP TABLE books, authors, categories CASCADE")
	for _, path := range []string{"/books", "/authors", "/books/1/edit", "/authors/1/edit"} {
		check(path, p.open(librarian, path), http.StatusInternalServerError, failure)
	}
	check("save a book that cannot be read", p.submit(librarian, "/books/1", bookForm("Typed", "1", "Author 001")), http.StatusInternalServerError, failure, `value="Typed"`)
	check("delete", p.browse(librarian, httptest.NewRequest(http.MethodDelete, "/books/1", nil)), http.StatusInternalServerError, failure)

	// The server cannot tell who the user is. It must not send a librarian to the sign-in
	// form, and it must not go on without the user.
	p.exec("DROP TABLE users CASCADE")
	remove := httptest.NewRequest(http.MethodDelete, "/books/1", nil)
	remove.Header.Set("HX-Request", "true")
	for name, send := range map[string]func() *httptest.ResponseRecorder{
		"session of a page": func() *httptest.ResponseRecorder { return p.open(librarian, "/") },
		"session of a form": func() *httptest.ResponseRecorder {
			return p.submit(librarian, "/books", bookForm("Typed", "1", "Author 001"))
		},
		"session of a delete": func() *httptest.ResponseRecorder { return p.browse(librarian, remove) },
	} {
		res := send()
		if res.Body.String() != failure {
			t.Errorf("%s: want only the text of the failure", name)
		}
		check(name, res, http.StatusInternalServerError, failure)
	}
	check("sign out", p.submit(librarian, "/logout", nil), http.StatusInternalServerError, "You are signed out in this browser.")
	typed := `value="typed@example.com"`
	check("register", p.submit("", "/register", registrationForm("typed@example.com", password, password, "")), http.StatusInternalServerError, failure, typed)
	for range auth.SignInFailuresPerAccount + 1 { // it says nothing about the password, so it does not count
		check("sign in", p.submit("", "/login", loginForm("typed@example.com", password, "")), http.StatusInternalServerError, failure, typed)
	}
}

// htmx replaces the row with the answer, so a successful one is empty. forms.js shows the
// plain text of a refused delete: it must tell the user what happened and what to do.
func TestDeleteBookExplainsARefusal(t *testing.T) {
	p, librarian := newLibrary(t, 3)
	p.account("reader@example.com", model.RoleReader)
	p.want(201, librarian, "POST", "/books/3/copies", `{"inventory_no":"INV-1"}`, nil)
	p.want(201, librarian, "POST", "/loans", `{"copy_id":1,"user_email":"reader@example.com"}`, nil)

	for _, step := range []struct {
		name, htmx, path string
		wantCode         int
		wantText         string
	}{
		{"a book without copies", "true", "/books/1", http.StatusOK, ""},
		{"the same without htmx", "", "/books/2", http.StatusOK, ""},
		{"a deleted book", "true", "/books/1", http.StatusNotFound, "This book is already deleted. Reload the page."},
		{"a book with a copy on loan", "true", "/books/3", http.StatusConflict, "A copy of this book is on loan. Take it back before you delete the book."},
	} {
		req := httptest.NewRequest(http.MethodDelete, step.path, nil)
		req.Header.Set("HX-Request", step.htmx)
		res := p.browse(librarian, req)
		if res.Code != step.wantCode || res.Body.String() != step.wantText {
			t.Fatalf("%s: got %d %q, want %d %q", step.name, res.Code, res.Body.String(), step.wantCode, step.wantText)
		}
		if kind := res.Header().Get("Content-Type"); step.wantText != "" && !strings.HasPrefix(kind, "text/plain") {
			t.Fatalf("%s: Content-Type = %q, want text/plain", step.name, kind)
		}
	}
	if left := p.ids("", "/books"); left != "[3]" {
		t.Errorf("the books %s are left, want only the book on loan", left)
	}
}

func TestFormAddressesNeedAKnownID(t *testing.T) {
	p, librarian := newLibrary(t, 1)
	before := p.catalog()
	for _, id := range []string{"99", "0", "-5", "abc", "9223372036854775808"} { // the last one is too large for int64
		for _, answer := range []struct {
			want string
			res  *httptest.ResponseRecorder
		}{
			{"Book not found.", p.open(librarian, "/books/"+id+"/edit")},
			{"Book not found.", p.submit(librarian, "/books/"+id, bookForm("Changed", "1", "Author 001"))},
			{"This book is already deleted.", p.browse(librarian, httptest.NewRequest(http.MethodDelete, "/books/"+id, nil))},
			{"Author not found.", p.open(librarian, "/authors/"+id+"/edit")},
			{"Author not found.", p.submit(librarian, "/authors/"+id, url.Values{"name": {"Changed"}})},
		} {
			if answer.res.Code != http.StatusNotFound || !strings.Contains(answer.res.Body.String(), answer.want) {
				t.Errorf("id %s: got %d, want 404 with %q: %s", id, answer.res.Code, answer.want, answer.res.Body.String())
			}
		}
	}
	if after := p.catalog(); after != before {
		t.Errorf("a wrong id changed the catalog\nfrom %s\nto   %s", before, after)
	}
}

func TestUpdateAuthorRejectsInvalidFormAndKeepsInput(t *testing.T) {
	p, librarian := newLibrary(t, 1)
	tests := []struct {
		name, field, value, wantErr string
	}{
		{"no name", "name", " ", "Name is required."},
		{"long name", "name", strings.Repeat("x", 256), "Name must be at most 255 characters long."},
		{"null character in the name", "name", "Frank\x00Herbert", "Name must not contain a null character."},
		{"null character in the bio", "bio", "Wrote Dune.\x00", "Bio must not contain a null character."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			form := url.Values{"name": {"Frank Herbert"}, "bio": {"Wrote Dune."}}
			form.Set(tt.field, tt.value)

			res := p.submit(librarian, "/authors/1", form)

			if res.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422", res.Code)
			}
			for _, want := range []string{tt.wantErr, "Wrote Dune.", `action="/authors/1"`} {
				if !strings.Contains(res.Body.String(), want) {
					t.Fatalf("the form has no %q: %s", want, res.Body.String())
				}
			}
		})
	}
	var author authorRow
	p.want(200, "", "GET", "/authors/1", "", &author)
	if author.FullName != "Author 001" || author.Bio != nil {
		t.Fatalf("a rejected form must change nothing, got %+v", author)
	}
}

// Names are not unique: two authors may share one. Each has an id, and a change of one
// must not touch the other.
func TestAuthorsWithOneNameStaySeparate(t *testing.T) {
	p, librarian := newLibrary(t, 0)
	p.addBook("Duets", "John Smith", "Jon Smith")

	// The second author gets the name of the first one, then both get a biography.
	for _, author := range [][2]string{{"/authors/2", "A poet."}, {"/authors/1", "A botanist."}} {
		if res := p.submit(librarian, author[0], url.Values{"name": {"John Smith"}, "bio": {author[1]}}); res.Code != http.StatusSeeOther {
			t.Fatalf("%s: status %d, want 303: %s", author[0], res.Code, res.Body.String())
		}
	}

	list := p.open(librarian, "/authors").Body.String()
	for _, want := range []string{`href="/authors/1/edit"`, "A botanist.", `href="/authors/2/edit"`, "A poet."} {
		if !strings.Contains(list, want) {
			t.Errorf("the list has no %s: %s", want, list)
		}
	}
	edit := p.open(librarian, "/authors/2/edit").Body.String()
	if !strings.Contains(edit, `action="/authors/2"`) || !strings.Contains(edit, "A poet.") || strings.Contains(edit, "A botanist.") {
		t.Errorf("the form must show the second author: %s", edit)
	}

	// The book gets one more author. The form knows only names, and a lookup by name would
	// find the first John Smith twice.
	if res := p.submit(librarian, "/books/1", bookForm("Duets", "Duets", "John Smith\r\nJohn Smith\r\nJane Doe")); res.Code != http.StatusSeeOther {
		t.Fatalf("add a co-author: status %d, want 303", res.Code)
	}
	var book bookRow
	p.want(200, "", "GET", "/books/1", "", &book)
	if book.authors() != "1:John Smith;2:John Smith;3:Jane Doe;" {
		t.Fatalf("the book must keep both John Smiths and get Jane Doe, got %s", book.authors())
	}
}

// One author can have thousands of books. The row shows the first ones by title and a
// link to all of them.
func TestAuthorRowShowsTheFirstBooks(t *testing.T) {
	p, _ := newLibrary(t, 0)
	for name, count := range map[string]int{"Agatha Christie": 11, "Jane Austen": 10} {
		for i := count; i > 0; i-- {
			p.addBook(fmt.Sprintf("%s %02d", name, i), name)
		}
	}

	body := p.open("", "/authors").Body.String()

	for _, name := range []string{"Agatha Christie", "Jane Austen"} {
		var got, want []string
		for _, title := range regexp.MustCompile(`<li>`+name+` (\d+)</li>`).FindAllStringSubmatch(body, -1) {
			got = append(got, title[1])
		}
		for i := 1; i <= 10; i++ {
			want = append(want, fmt.Sprintf("%02d", i))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: books %v, want the first 10 in order", name, got)
		}
	}
	if !strings.Contains(body, `href="/books?q=Agatha+Christie"`) || strings.Contains(body, `href="/books?q=Jane+Austen"`) {
		t.Errorf("only the author with more books needs a link to all of them: %s", body)
	}
}

func TestEmptyListsSayWhy(t *testing.T) {
	p := newEmptyProduct(t)
	for path, want := range map[string]string{
		"/books":             "No books are available in the library yet.",
		"/books?q=dune":      "No books match your search.",
		"/authors":           "No authors are available in the library yet.",
		"/authors?q=herbert": "No authors match your search.",
	} {
		if res := p.open("", path); res.Code != http.StatusOK || !strings.Contains(res.Body.String(), want) {
			t.Errorf("%s: got %d, want 200 with %q: %s", path, res.Code, want, res.Body.String())
		}
	}
	p.addBook("Emma", "Jane Austen")
	if list := p.open("", "/authors").Body.String(); !strings.Contains(list, "No biography yet.") {
		t.Errorf("the list must say that an author has no biography: %s", list)
	}
}

func TestListsShowPagesOf50Rows(t *testing.T) {
	p, _ := newLibrary(t, 150)
	row := regexp.MustCompile(`<td>Author (\d+)</td>`)
	link := regexp.MustCompile(`<a class="button secondary" rel="(prev|next)" href="([^"]+)">`)

	tests := []struct {
		query       string
		first, last string
		prev, next  string // "" means that there is no such link
	}{
		{query: "", first: "001", last: "050", next: "?page=2"},
		{query: "?page=2", first: "051", last: "100", prev: "PATH", next: "?page=3"},
		{query: "?page=3", first: "101", last: "150", prev: "?page=2"}, // a full last page
		{query: "?q=book", first: "001", last: "050", next: "?page=2&q=book"},
		{query: "?q=book&page=2", first: "051", last: "100", prev: "?q=book", next: "?page=3&q=book"},
		{query: "?q=book+12", first: "120", last: "129"},
		{query: "?q=%zz", first: "001", last: "050", next: "?page=2"},
		{query: "?page=0", first: "001", last: "050", next: "?page=2"},
		{query: "?page=-1", first: "001", last: "050", next: "?page=2"},
		{query: "?page=abc", first: "001", last: "050", next: "?page=2"},
		{query: "?page=9223372036854775807", first: "001", last: "050", next: "?page=2"},
		{query: "?page=99999999999999999999", first: "001", last: "050", next: "?page=2"},
	}
	for _, path := range []string{"/books", "/authors"} {
		for _, tt := range tests {
			t.Run(path+tt.query, func(t *testing.T) {
				res := p.open("", path+tt.query)
				if res.Code != http.StatusOK {
					t.Fatalf("status %d, want 200", res.Code)
				}
				rows := row.FindAllStringSubmatch(res.Body.String(), -1)
				if len(rows) == 0 || rows[0][1] != tt.first || rows[len(rows)-1][1] != tt.last {
					t.Fatalf("got %d rows %v, want rows %s to %s", len(rows), rows, tt.first, tt.last)
				}
				want := map[string]string{}
				for rel, target := range map[string]string{"prev": tt.prev, "next": tt.next} {
					if target != "" {
						want[rel] = path + strings.TrimPrefix(target, "PATH")
					}
				}
				got := map[string]string{}
				for _, match := range link.FindAllStringSubmatch(res.Body.String(), -1) {
					got[match[1]] = html.UnescapeString(match[2])
				}
				if !maps.Equal(got, want) || strings.Contains(res.Body.String(), `class="pager"`) != (len(want) > 0) {
					t.Fatalf("links %v, want %v", got, want)
				}
			})
		}
		if body := p.open("", path+"?page=2").Body.String(); !strings.Contains(body, "<span>Page 2</span>") {
			t.Errorf("%s?page=2 does not show its number: %s", path, body)
		}
		// Beyond the last page the visitor goes back to the first one.
		for query, want := range map[string]string{"?page=4": path, "?page=4&q=book": path + "?q=book"} {
			if res := p.open("", path+query); res.Code != http.StatusSeeOther || res.Header().Get("Location") != want {
				t.Errorf("%s%s: got %d to %q, want 303 to %s", path, query, res.Code, res.Header().Get("Location"), want)
			}
		}
	}
}

// The search field must stay in the page while the visitor types: a new field would lose
// the text typed during the request.
func TestLiveSearchReplacesOnlyTheResults(t *testing.T) {
	p, _ := newLibrary(t, 1)
	formTag := regexp.MustCompile(`<form class="search-form"[^>]*>`)
	for _, path := range []string{"/books", "/authors"} {
		body := p.open("", path+"?q=%20001%00%FF").Body.String()

		form := formTag.FindString(body)
		for _, want := range []string{`action="` + path + `" method="get"`, `hx-get="` + path + `"`, `hx-trigger="input changed delay:250ms"`, `hx-target="#results"`, `hx-select="#results"`, `hx-swap="outerHTML"`, `hx-replace-url="true"`} {
			if !strings.Contains(form, want) {
				t.Errorf("%s: the search form has no %s: %s", path, want, form)
			}
		}
		field, results, table := strings.Index(body, `name="q"`), strings.Index(body, `<div id="results">`), strings.Index(body, "<table")
		if filled(body).Get("q") != "001" || results < field || table < results {
			t.Errorf("%s: want the field with its text, then #results with the table inside; positions are %d, %d, %d", path, field, results, table)
		}
	}
}

// htmx gets the same page as a browser and takes its part out of it (hx-select). With two
// answers for one address the Back button could show a part as the whole page.
func TestHTMXGetsTheSamePagesAsABrowser(t *testing.T) {
	p, librarian := newLibrary(t, 1)
	clock := regexp.MustCompile(`\w+, \d+ \w+ \d{4} [\d:]+`) // it can tick between the two requests
	public := []string{"/", "/books", "/books?q=001", "/authors", "/authors?q=001", "/login", "/register"}
	for token, paths := range map[string][]string{
		"":        public,
		librarian: append(public, "/books/new", "/books/1/edit", "/authors/1/edit", "/account"),
	} {
		for _, path := range paths {
			want := clock.ReplaceAllString(p.open(token, path).Body.String(), "")
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("HX-Request", "true")
			res := p.browse(token, req)
			got := clock.ReplaceAllString(res.Body.String(), "")
			if res.Code != http.StatusOK || !strings.Contains(got, "<html") || got != want {
				t.Errorf("%s: htmx gets %d %.200s\nand a browser gets %.200s", path, res.Code, got, want)
			}
			address, _, _ := strings.Cut(path, "?")
			if token == "" && (strings.Count(got, "nav-link active") != 1 || !strings.Contains(got, `<a href="`+address+`" class="nav-link active">`)) {
				t.Errorf("%s: the navigation must mark this page and no other: %.1500s", path, got)
			}
			if vary := res.Header().Values("Vary"); slices.Contains(vary, "HX-Request") {
				t.Errorf("%s: Vary = %q, but the answer is the same for all", path, vary)
			}
		}
	}
}

// A saved book or author can be on any page, so saving opens the page that shows it.
func TestSavingOpensThePageWithTheRow(t *testing.T) {
	p, librarian := newLibrary(t, 120)
	changed := url.Values{"name": {"Changed"}}
	tests := []struct {
		name string
		path string
		form url.Values
		want string
	}{
		{"new book", "/books", bookForm("New book", "new-1", "Author 001"), "/books?page=3#book-row-121"},
		{"book on page 1", "/books/50", bookForm("Changed", "changed-50", "Author 050"), "/books#book-row-50"},
		{"book on page 2", "/books/51", bookForm("Changed", "changed-51", "Author 051"), "/books?page=2#book-row-51"},
		{"author on page 1", "/authors/50", changed, "/authors#author-row-50"},
		{"author on page 3", "/authors/101", changed, "/authors?page=3#author-row-101"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := p.submit(librarian, tt.path, tt.form)
			location := res.Header().Get("Location")
			if res.Code != http.StatusSeeOther || location != tt.want {
				t.Fatalf("got %d to %q, want 303 to %s", res.Code, location, tt.want)
			}
			address, row, _ := strings.Cut(location, "#")
			if body := p.open("", address).Body.String(); !strings.Contains(body, `<tr id="`+row+`">`) {
				t.Fatalf("%s does not show the row %s", address, row)
			}
		})
	}
}

// The change is stored when the server asks for the place of the row. An error page at
// that point would make the user save it again.
func TestSavingSucceedsWithoutAPosition(t *testing.T) {
	log := requestLog(t)
	p, librarian := newLibrary(t, 1)
	err := p.db.Callback().Query().After("gorm:query").Register("test:lose_position", func(db *gorm.DB) {
		if strings.Contains(db.Statement.SQL.String(), "id <=") {
			_ = db.AddError(errors.New("connection lost"))
		}
	})
	if err != nil {
		t.Fatalf("register the callback: %v", err)
	}
	for want, res := range map[string]*httptest.ResponseRecorder{
		"/books#book-row-1":     p.submit(librarian, "/books/1", bookForm("Changed", "1", "Author 001")),
		"/authors#author-row-1": p.submit(librarian, "/authors/1", url.Values{"name": {"Changed"}}),
	} {
		if res.Code != http.StatusSeeOther || res.Header().Get("Location") != want {
			t.Errorf("got %d to %q, want 303 to %s", res.Code, res.Header().Get("Location"), want)
		}
	}
	if strings.Count(log.String(), "connection lost") != 2 {
		t.Errorf("the request log does not say why the first page opened: %s", log.String())
	}
}
