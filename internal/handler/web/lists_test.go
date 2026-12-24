package web

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"libratrack/internal/model"
	"libratrack/internal/repository"
)

// addBooks creates count books. Every book has its own author, so both lists have count
// rows and row n shows "Author n" in one cell.
func addBooks(t *testing.T, repo repository.BookRepository, count int) {
	t.Helper()
	for i := 1; i <= count; i++ {
		mustCreate(t, repo, model.Book{
			Title: fmt.Sprintf("Book %03d", i), ISBN: fmt.Sprintf("isbn-%d", i),
			Category: model.Category{Name: "Fiction"},
			Authors:  []model.Author{{FullName: fmt.Sprintf("Author %03d", i)}},
		})
	}
}

// openPage sends a GET request to handler. An id above 0 becomes the {id} of the path.
func openPage(handler http.HandlerFunc, target string, id int) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if id > 0 {
		req.SetPathValue("id", strconv.Itoa(id))
	}
	res := httptest.NewRecorder()
	handler(res, req)
	return res
}

// submitForm posts form to handler, with id as the {id} of the path.
func submitForm(handler http.HandlerFunc, target string, id int, form url.Values) *httptest.ResponseRecorder {
	req := postForm(target, form)
	req.SetPathValue("id", strconv.Itoa(id))
	res := httptest.NewRecorder()
	handler(res, req)
	return res
}

func bookForm(title, isbn, author string) url.Values {
	return url.Values{"title": {title}, "isbn": {isbn}, "author": {author}, "category": {"Fiction"}}
}

// The search field must stay in the page while the visitor types: a new field would lose
// the text typed during the request.
func TestLiveSearchReplacesOnlyTheResults(t *testing.T) {
	repo := repository.NewInMemoryBookRepository()
	addBooks(t, repo, 1)
	h := NewHandler(repo)
	formTag := regexp.MustCompile(`<form class="search-form"[^>]*>`)

	for path, handler := range map[string]http.HandlerFunc{"/books": h.ListBooksPage, "/authors": h.AuthorsPage} {
		t.Run(path, func(t *testing.T) {
			body := openPage(handler, path+"?q=001", 0).Body.String()

			form := formTag.FindString(body)
			for _, want := range []string{`hx-get="` + path + `"`, `hx-target="#results"`, `hx-select="#results"`, `hx-swap="outerHTML"`, `hx-replace-url="true"`} {
				if !strings.Contains(form, want) {
					t.Errorf("the search form has no %s: %s", want, form)
				}
			}
			field, results, table := strings.Index(body, `id="q"`), strings.Index(body, `<div id="results">`), strings.Index(body, "<table")
			if field < 0 || results < field || table < results {
				t.Errorf("want the field, then #results with the table inside; positions are %d, %d, %d", field, results, table)
			}
		})
	}
}

// An htmx request gets a part of the page from the same address. Without Vary a browser
// may show that part as the whole page when the visitor goes back.
func TestPagesVaryByTheKindOfRequest(t *testing.T) {
	h := NewHandler(repository.NewInMemoryBookRepository())
	for target, handler := range map[string]http.HandlerFunc{"/books?q=dune": h.ListBooksPage, "/clock": h.Clock} {
		for _, htmx := range []string{"", "true"} {
			req := httptest.NewRequest(http.MethodGet, target, nil)
			req.Header.Set("HX-Request", htmx)
			res := httptest.NewRecorder()

			handler(res, req)

			if got := res.Header().Values("Vary"); len(got) != 1 || got[0] != "HX-Request" {
				t.Errorf("%s with HX-Request %q: Vary = %q, want HX-Request", target, htmx, got)
			}
		}
	}
}

// htmx can keep copies of visited pages in localStorage. They hold the email of the user
// and would stay there after signing out, for the next person at a shared computer.
func TestPagesLeaveNoCopiesInTheBrowser(t *testing.T) {
	h := NewHandler(repository.NewInMemoryBookRepository())
	body := html.UnescapeString(openPage(h.ListBooksPage, "/books", 0).Body.String())
	if !strings.Contains(body, `<meta name="htmx-config"`) || !strings.Contains(body, `"historyCacheSize":0`) {
		t.Fatalf("the htmx configuration must turn off the history cache: %.600s", body)
	}
}

func TestEmptyListsSayWhy(t *testing.T) {
	h := NewHandler(repository.NewInMemoryBookRepository())
	tests := []struct {
		handler http.HandlerFunc
		target  string
		want    string
	}{
		{h.ListBooksPage, "/books", "No books are available in the library yet."},
		{h.ListBooksPage, "/books?q=dune", "No books match your search."},
		{h.AuthorsPage, "/authors", "No authors are available in the library yet."},
		{h.AuthorsPage, "/authors?q=herbert", "No authors match your search."},
	}
	for _, tt := range tests {
		t.Run(tt.target, func(t *testing.T) {
			res := openPage(tt.handler, tt.target, 0)
			if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), tt.want) {
				t.Fatalf("got %d, want 200 with %q: %s", res.Code, tt.want, res.Body.String())
			}
		})
	}
}

func TestListsShowPagesOf50Rows(t *testing.T) {
	repo := repository.NewInMemoryBookRepository()
	addBooks(t, repo, 120)
	h := NewHandler(repo)
	row := regexp.MustCompile(`<td>Author (\d+)</td>`)
	link := regexp.MustCompile(`<a class="button secondary" rel="(prev|next)" href="([^"]+)">`)

	tests := []struct {
		query       string
		first, last string
		prev, next  string // "" means that there is no such link
	}{
		{query: "", first: "001", last: "050", next: "?page=2"},
		{query: "?page=2", first: "051", last: "100", prev: "PATH", next: "?page=3"},
		{query: "?page=3", first: "101", last: "120", prev: "?page=2"},
		{query: "?q=book", first: "001", last: "050", next: "?page=2&q=book"},
		{query: "?q=book&page=2", first: "051", last: "100", prev: "?q=book", next: "?page=3&q=book"},
		{query: "?q=book+12", first: "120", last: "120"},
		{query: "?page=0", first: "001", last: "050", next: "?page=2"},
		{query: "?page=-1", first: "001", last: "050", next: "?page=2"},
		{query: "?page=abc", first: "001", last: "050", next: "?page=2"},
		{query: "?page=9223372036854775807", first: "001", last: "050", next: "?page=2"},
		{query: "?page=99999999999999999999", first: "001", last: "050", next: "?page=2"},
	}
	for path, handler := range map[string]http.HandlerFunc{"/books": h.ListBooksPage, "/authors": h.AuthorsPage} {
		for _, tt := range tests {
			t.Run(path+tt.query, func(t *testing.T) {
				res := openPage(handler, path+tt.query, 0)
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
				if fmt.Sprint(got) != fmt.Sprint(want) {
					t.Fatalf("links %v, want %v", got, want)
				}
			})
		}
		t.Run(path+" beyond the last page", func(t *testing.T) {
			for query, want := range map[string]string{"?page=4": path, "?page=4&q=book": path + "?q=book"} {
				res := openPage(handler, path+query, 0)
				if res.Code != http.StatusSeeOther || res.Header().Get("Location") != want {
					t.Errorf("%s: got %d to %q, want 303 to %s", query, res.Code, res.Header().Get("Location"), want)
				}
			}
		})
	}
}

// A saved book or author can be on any page, so saving opens the page that shows it.
func TestSavingOpensThePageWithTheRow(t *testing.T) {
	repo := repository.NewInMemoryBookRepository()
	addBooks(t, repo, 120)
	h := NewHandler(repo)
	author := func(name string) url.Values { return url.Values{"name": {name}} }

	tests := []struct {
		name string
		res  *httptest.ResponseRecorder
		list http.HandlerFunc
		want string
	}{
		{"new book", submitForm(h.CreateBook, "/books", 0, bookForm("New book", "new-1", "Author 001")), h.ListBooksPage, "/books?page=3#book-row-121"},
		{"book on page 1", submitForm(h.UpdateBook, "/books/50", 50, bookForm("Changed", "isbn-50", "Author 050")), h.ListBooksPage, "/books#book-row-50"},
		{"book on page 2", submitForm(h.UpdateBook, "/books/51", 51, bookForm("Changed", "isbn-51", "Author 051")), h.ListBooksPage, "/books?page=2#book-row-51"},
		{"author on page 1", submitForm(h.UpdateAuthor, "/authors/50", 50, author("Changed")), h.AuthorsPage, "/authors#author-row-50"},
		{"author on page 3", submitForm(h.UpdateAuthor, "/authors/101", 101, author("Changed")), h.AuthorsPage, "/authors?page=3#author-row-101"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			location := tt.res.Header().Get("Location")
			if tt.res.Code != http.StatusSeeOther || location != tt.want {
				t.Fatalf("got %d to %q, want 303 to %s", tt.res.Code, location, tt.want)
			}
			address, row, _ := strings.Cut(location, "#")
			if body := openPage(tt.list, address, 0).Body.String(); !strings.Contains(body, `<tr id="`+row+`">`) {
				t.Fatalf("%s does not show the row %s", address, row)
			}
		})
	}
}

// lostPositions saves everything, but cannot tell where a row is.
type lostPositions struct{ repository.BookRepository }

func (lostPositions) BookPosition(context.Context, int) (int, error) {
	return 0, errors.New("connection lost")
}

func (lostPositions) AuthorPosition(context.Context, int) (int, error) {
	return 0, errors.New("connection lost")
}

// The change is stored at that point, so an error page would make the user save it again.
func TestSavingSucceedsWithoutAPosition(t *testing.T) {
	repo := repository.NewInMemoryBookRepository()
	addBooks(t, repo, 1)
	h := NewHandler(lostPositions{repo})
	tests := map[string]*httptest.ResponseRecorder{
		"/books#book-row-2":     submitForm(h.CreateBook, "/books", 0, bookForm("New book", "new-1", "Author 001")),
		"/books#book-row-1":     submitForm(h.UpdateBook, "/books/1", 1, bookForm("Changed", "isbn-1", "Author 001")),
		"/authors#author-row-1": submitForm(h.UpdateAuthor, "/authors/1", 1, url.Values{"name": {"Changed"}}),
	}
	for want, res := range tests {
		if res.Code != http.StatusSeeOther || res.Header().Get("Location") != want {
			t.Errorf("got %d to %q, want 303 to %s", res.Code, res.Header().Get("Location"), want)
		}
	}
}

// Names are not unique: two authors may share one. Each has an id, and a change of one
// must not touch the other.
func TestAuthorsWithOneNameStaySeparate(t *testing.T) {
	repo := repository.NewInMemoryBookRepository()
	mustCreate(t, repo, model.Book{Title: "Herbs", ISBN: "1", Category: model.Category{Name: "Science"}, Authors: []model.Author{{FullName: "John Smith"}}})
	mustCreate(t, repo, model.Book{Title: "Odes", ISBN: "2", Category: model.Category{Name: "Poetry"}, Authors: []model.Author{{FullName: "Jon Smith"}}})
	h := NewHandler(repo)

	// The second author gets the name of the first one, then both get a biography.
	for _, change := range []struct {
		id  int
		bio string
	}{{2, "A poet."}, {1, "A botanist."}} {
		res := submitForm(h.UpdateAuthor, "/authors/"+strconv.Itoa(change.id), change.id, url.Values{"name": {"John Smith"}, "bio": {change.bio}})
		if res.Code != http.StatusSeeOther {
			t.Fatalf("author %d: status %d, want 303: %s", change.id, res.Code, res.Body.String())
		}
	}

	list := openPage(h.AuthorsPage, "/authors", 0).Body.String()
	for _, want := range []string{`href="/authors/1/edit"`, "A botanist.", `href="/authors/2/edit"`, "A poet."} {
		if !strings.Contains(list, want) {
			t.Errorf("the list has no %s: %s", want, list)
		}
	}
	edit := openPage(h.EditAuthorPage, "/authors/2/edit", 2).Body.String()
	if !strings.Contains(edit, `action="/authors/2"`) || !strings.Contains(edit, "A poet.") || strings.Contains(edit, "A botanist.") {
		t.Errorf("the form must show the second author: %s", edit)
	}

	// The book of the second John Smith gets a co-author. The form knows only names, and
	// a lookup by name would find the first John Smith.
	res := submitForm(h.UpdateBook, "/books/2", 2, bookForm("Odes", "2", "John Smith\r\nJane Doe"))
	if res.Code != http.StatusSeeOther {
		t.Fatalf("add a co-author: status %d, want 303", res.Code)
	}
	book, err := repo.GetByID(context.Background(), 2)
	if err != nil || len(book.Authors) != 2 || book.Authors[0].Bio == nil || *book.Authors[0].Bio != "A poet." {
		t.Fatalf("the book must keep its own John Smith and get Jane Doe, got %+v, %v", book.Authors, err)
	}
}

func TestAuthorAddressNeedsAKnownID(t *testing.T) {
	repo := repository.NewInMemoryBookRepository()
	addBooks(t, repo, 1)
	h := NewHandler(repo)
	for id, want := range map[string]int{"99": http.StatusNotFound, "0": http.StatusBadRequest, "Author 001": http.StatusBadRequest} {
		for name, handler := range map[string]http.HandlerFunc{http.MethodGet: h.EditAuthorPage, http.MethodPost: h.UpdateAuthor} {
			req := postForm("/authors/x", url.Values{"name": {"Changed"}})
			req.SetPathValue("id", id)
			req.SetPathValue("name", id)
			res := httptest.NewRecorder()

			handler(res, req)

			if res.Code != want {
				t.Errorf("%s with id %q: status %d, want %d", name, id, res.Code, want)
			}
		}
	}
}

// One author can have thousands of books. The row shows the first ones by title and a
// link to the rest.
func TestAuthorRowShowsTheFirstBooks(t *testing.T) {
	repo := repository.NewInMemoryBookRepository()
	for _, author := range []struct {
		name  string
		books int
	}{{"Agatha Christie", 11}, {"Jane Austen", 10}} {
		for i := author.books; i > 0; i-- {
			mustCreate(t, repo, model.Book{
				Title: fmt.Sprintf("%s %02d", author.name, i), ISBN: fmt.Sprintf("%s-%d", author.name, i),
				Category: model.Category{Name: "Fiction"}, Authors: []model.Author{{FullName: author.name}},
			})
		}
	}

	body := openPage(NewHandler(repo).AuthorsPage, "/authors", 0).Body.String()

	titles := regexp.MustCompile(`<li>(Agatha Christie|Jane Austen) (\d+)</li>`).FindAllStringSubmatch(body, -1)
	if len(titles) != 20 || titles[0][2] != "01" || titles[9][2] != "10" || titles[19][2] != "10" {
		t.Errorf("want the first 10 titles of each author in order, got %v", titles)
	}
	if !strings.Contains(body, `href="/books?q=Agatha+Christie"`) || strings.Contains(body, `href="/books?q=Jane+Austen"`) {
		t.Errorf("only the author with more books needs a link to all of them: %s", body)
	}
}
