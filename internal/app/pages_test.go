package app_test

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"testing"

	"libratrack/internal/model"
)

// bookRow is the part of a book that the page tests read.
type bookRow struct {
	ID      int
	Price   *float64
	Authors []struct {
		ID       int
		FullName string `json:"full_name"`
	}
}

func (b bookRow) authors() string {
	out := ""
	for _, author := range b.Authors {
		out += fmt.Sprintf("%d:%s;", author.ID, author.FullName)
	}
	return out
}

var authorField = regexp.MustCompile(`(?s)<textarea id="author"[^>]*>(.*?)</textarea>`)

// A comma is a normal part of an author name. The form must not cut the name at it: a
// change of the price would then replace the author with two new ones.
func TestPages_BookFormKeepsAuthorsWithACommaInTheName(t *testing.T) {
	p := newProduct(t)
	_, staff := p.account("api@example.com", model.RoleLibrarian)
	session := p.signIn("staff@example.com", model.RoleLibrarian)

	var category, orwell, king struct{ ID int }
	p.want(201, staff, "POST", "/categories", `{"name":"Comma"}`, &category)
	p.want(201, staff, "POST", "/authors", `{"full_name":"Orwell,George"}`, &orwell)
	p.want(201, staff, "POST", "/authors", `{"full_name":"King, Stephen"}`, &king)
	var book bookRow
	p.want(201, staff, "POST", "/books", fmt.Sprintf(
		`{"title":"Commas","isbn":"comma-1","category_id":%d,"author_ids":[%d,%d]}`, category.ID, orwell.ID, king.ID), &book)
	before := book.authors()
	path := fmt.Sprintf("/books/%d", book.ID)

	page := p.open(session, path+"/edit")
	field := authorField.FindStringSubmatch(page.Body.String())
	if page.Code != http.StatusOK || field == nil {
		t.Fatalf("the edit form has no author field: status %d, %s", page.Code, page.Body.String())
	}
	shown := html.UnescapeString(field[1])
	if want := "Orwell,George\nKing, Stephen"; shown != want {
		t.Fatalf("the form shows the authors %q, want one on each line: %q", shown, want)
	}

	// A browser sends the line breaks of a textarea as CRLF.
	form := url.Values{
		"title": {"Commas"}, "isbn": {"comma-1"}, "category": {"Comma"}, "price": {"10"},
		"author": {"Orwell,George\r\nKing, Stephen"},
	}
	if res := p.submit(session, path, form); res.Code != http.StatusSeeOther {
		t.Fatalf("save the price: status %d, %s", res.Code, res.Body.String())
	}
	p.want(200, "", "GET", path, "", &book)
	if book.Price == nil || *book.Price != 10 || book.authors() != before {
		t.Fatalf("after a change of the price: price %v, authors %s; want 10 and %s", book.Price, book.authors(), before)
	}

	form.Set("title", "One author")
	form.Set("isbn", "comma-2")
	form.Set("author", "Herbert, Frank")
	if res := p.submit(session, "/books", form); res.Code != http.StatusSeeOther {
		t.Fatalf("create a book: status %d, %s", res.Code, res.Body.String())
	}
	var created []bookRow
	p.want(200, "", "GET", fmt.Sprintf("/books?category_id=%d&page=2&limit=1", category.ID), "", &created)
	if len(created) != 1 || len(created[0].Authors) != 1 || created[0].Authors[0].FullName != "Herbert, Frank" {
		t.Fatalf("the new book is %+v, want the one author \"Herbert, Frank\"", created)
	}
}
