package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"libratrack/internal/model"
	"libratrack/internal/repository"
)

func mustCreate(t *testing.T, repo repository.BookRepository, book model.Book) model.Book {
	t.Helper()
	created, err := repo.Create(context.Background(), book)
	if err != nil {
		t.Fatalf("create book: %v", err)
	}
	return created
}

func postForm(target string, values url.Values) *http.Request {
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req
}

func TestBooksPageContainsMainNavigation(t *testing.T) {
	h := NewHandler(repository.NewInMemoryBookRepository())
	res := httptest.NewRecorder()

	h.ListBooksPage(res, httptest.NewRequest(http.MethodGet, "/books", nil))

	if res.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", res.Code)
	}
	body := res.Body.String()
	for _, link := range []string{`href="/"`, `href="/authors"`} {
		if !strings.Contains(body, link) {
			t.Fatalf("expected navigation link %s in books page, got: %s", link, body)
		}
	}
	// The in-memory catalog has no accounts, so it offers no sign-in.
	if strings.Contains(body, `href="/login"`) {
		t.Fatalf("expected no sign-in link without accounts, got: %s", body)
	}
	if !strings.Contains(body, `src="/static/js/htmx.min.js"`) {
		t.Fatalf("expected the page to load the bundled htmx, got: %s", body)
	}
}

func TestCreateBookPageUsesLeftAlignedBackLink(t *testing.T) {
	h := NewHandler(repository.NewInMemoryBookRepository())
	res := httptest.NewRecorder()

	h.NewBookPage(res, httptest.NewRequest(http.MethodGet, "/books/new", nil))

	if res.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", res.Code)
	}
	body := res.Body.String()
	for _, want := range []string{"Back to list", "form-actions left", `name="isbn"`, `<option value="available" selected>`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected %q in create form, got: %s", want, body)
		}
	}
}

func TestBooksPageFiltersByQueryAndPreservesSearchValue(t *testing.T) {
	repo := repository.NewInMemoryBookRepository()
	mustCreate(t, repo, model.Book{Title: "Clean Architecture", ISBN: "1", Category: model.Category{Name: "Design"}, Authors: []model.Author{{FullName: "Robert Martin"}}})
	mustCreate(t, repo, model.Book{Title: "Go in Practice", ISBN: "2", Category: model.Category{Name: "Programming"}, Authors: []model.Author{{FullName: "Matt Butcher"}}})
	h := NewHandler(repo)
	res := httptest.NewRecorder()

	h.ListBooksPage(res, httptest.NewRequest(http.MethodGet, "/books?q=go", nil))

	body := res.Body.String()
	if !strings.Contains(body, "Go in Practice") {
		t.Fatalf("expected filtered book in page, got: %s", body)
	}
	if strings.Contains(body, "Clean Architecture") {
		t.Fatalf("expected non-matching book to be filtered out, got: %s", body)
	}
	if !strings.Contains(body, `value="go"`) {
		t.Fatalf("expected books search query preserved in form, got: %s", body)
	}
}

func TestCreateBookRejectsInvalidFormAndKeepsInput(t *testing.T) {
	valid := url.Values{"title": {"Dune"}, "isbn": {"9780441172719"}, "author": {"Frank Herbert"}, "category": {"Science Fiction"}}
	with := func(key, value string) url.Values {
		values := url.Values{}
		for k, v := range valid {
			values[k] = v
		}
		values.Set(key, value)
		return values
	}

	tests := []struct {
		name    string
		form    url.Values
		wantErr string
	}{
		{name: "missing title", form: with("title", " "), wantErr: "Title is required."},
		{name: "missing isbn", form: with("isbn", ""), wantErr: "ISBN is required."},
		{name: "missing author", form: with("author", " \r\n "), wantErr: "Author is required."},
		{name: "unknown status", form: with("status", "lost"), wantErr: "Status must be"},
		{name: "negative price", form: with("price", "-1"), wantErr: "Price must be"},
		{name: "price is not a number", form: with("price", "ten"), wantErr: "Price must be"},
		{name: "long title", form: with("title", strings.Repeat("x", 256)), wantErr: "Title must be at most 255 characters long."},
		{name: "long isbn", form: with("isbn", strings.Repeat("9780441172719", 5)), wantErr: "ISBN must be at most 64 characters long."},
		{name: "long name of the second author", form: with("author", "Frank Herbert\r\n"+strings.Repeat("x", 256)), wantErr: "Author name must be at most 255 characters long."},
		{name: "long category", form: with("category", strings.Repeat("x", 256)), wantErr: "Category must be at most 255 characters long."},
		{name: "null character", form: with("title", "Du\x00ne"), wantErr: "Title must not contain a null character."},
		{name: "invalid UTF-8", form: with("category", "\xff"), wantErr: "Category must be valid UTF-8 text."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := repository.NewInMemoryBookRepository()
			res := httptest.NewRecorder()

			NewHandler(repo).CreateBook(res, postForm("/books", tt.form))

			if res.Code != http.StatusUnprocessableEntity {
				t.Fatalf("expected 422, got %d", res.Code)
			}
			body := res.Body.String()
			if !strings.Contains(body, tt.wantErr) {
				t.Fatalf("expected error %q in the form, got: %s", tt.wantErr, body)
			}
			if !strings.Contains(body, `value="9780441172719"`) && !strings.HasSuffix(tt.name, "isbn") {
				t.Fatalf("expected the submitted values to stay in the form, got: %s", body)
			}
			if books, _ := repo.List(context.Background(), repository.BookFilter{}); len(books) != 0 {
				t.Fatalf("an invalid form must not create a book, got %d", len(books))
			}
		})
	}
}

func TestCreateBookStoresStatusPriceAndSeveralAuthors(t *testing.T) {
	repo := repository.NewInMemoryBookRepository()
	res := httptest.NewRecorder()
	form := url.Values{
		"title": {"The Go Programming Language"}, "isbn": {"9780134190440"},
		"author": {"Alan Donovan\r\nBrian Kernighan"}, "category": {"Programming"},
		"status": {"checked_out"}, "price": {"39.5"},
	}

	NewHandler(repo).CreateBook(res, postForm("/books", form))

	if res.Code != http.StatusSeeOther {
		t.Fatalf("expected redirect 303, got %d: %s", res.Code, res.Body.String())
	}
	book, err := repo.GetByID(context.Background(), 1)
	if err != nil {
		t.Fatalf("expected the book to be stored: %v", err)
	}
	if book.ISBN != "9780134190440" || book.Status != model.BookStatusCheckedOut {
		t.Fatalf("unexpected isbn/status: %q %q", book.ISBN, book.Status)
	}
	if book.Price == nil || *book.Price != 39.5 {
		t.Fatalf("expected price 39.5, got %v", book.Price)
	}
	if len(book.Authors) != 2 || book.AuthorNames() != "Alan Donovan, Brian Kernighan" {
		t.Fatalf("expected two authors, got %#v", book.Authors)
	}
	if book.Description != nil {
		t.Fatalf("status and price must not be packed into the description, got %q", *book.Description)
	}
}

func TestUpdateBookKeepsFieldsTheFormDoesNotShow(t *testing.T) {
	repo := repository.NewInMemoryBookRepository()
	year, description := 1949, "Classic dystopian novel."
	created := mustCreate(t, repo, model.Book{
		Title: "1984", ISBN: "9780451524935", PublishedYear: &year, Description: &description,
		Category: model.Category{Name: "Science Fiction"}, Authors: []model.Author{{FullName: "George Orwell"}},
	})
	req := postForm("/books/1", url.Values{
		"title": {"Nineteen Eighty-Four"}, "isbn": {"9780451524935"}, "author": {"George Orwell"},
		"category": {"Science Fiction"}, "status": {"archived"}, "price": {"12"},
	})
	req.SetPathValue("id", "1")
	res := httptest.NewRecorder()

	NewHandler(repo).UpdateBook(res, req)

	if res.Code != http.StatusSeeOther {
		t.Fatalf("expected redirect 303, got %d: %s", res.Code, res.Body.String())
	}
	got, _ := repo.GetByID(context.Background(), created.ID)
	if got.Title != "Nineteen Eighty-Four" || got.ISBN != "9780451524935" || got.Status != model.BookStatusArchived {
		t.Fatalf("form fields were not saved: %#v", got)
	}
	if got.PublishedYear == nil || *got.PublishedYear != 1949 || got.Description == nil || *got.Description != description {
		t.Fatalf("published year and description must be kept, got %v %v", got.PublishedYear, got.Description)
	}
}

func TestEditAndUpdateUnknownBook(t *testing.T) {
	h := NewHandler(repository.NewInMemoryBookRepository())

	edit := httptest.NewRequest(http.MethodGet, "/books/7/edit", nil)
	edit.SetPathValue("id", "7")
	res := httptest.NewRecorder()
	h.EditBookPage(res, edit)
	if res.Code != http.StatusNotFound {
		t.Fatalf("edit of an unknown book: expected 404, got %d", res.Code)
	}

	bad := httptest.NewRequest(http.MethodGet, "/books/abc/edit", nil)
	bad.SetPathValue("id", "abc")
	res = httptest.NewRecorder()
	h.EditBookPage(res, bad)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("edit with a bad id: expected 400, got %d", res.Code)
	}
}

func TestDeleteBookWithHTMX(t *testing.T) {
	repo := repository.NewInMemoryBookRepository()
	mustCreate(t, repo, model.Book{Title: "Dune", ISBN: "1", Category: model.Category{Name: "SF"}, Authors: []model.Author{{FullName: "Frank Herbert"}}})
	h := NewHandler(repo)

	req := httptest.NewRequest(http.MethodDelete, "/books/1", nil)
	req.SetPathValue("id", "1")
	req.Header.Set("HX-Request", "true")
	res := httptest.NewRecorder()
	h.DeleteBook(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 for an htmx delete, got %d", res.Code)
	}

	res = httptest.NewRecorder()
	h.DeleteBook(res, req)
	if res.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for a deleted book, got %d", res.Code)
	}
}

// failingBooks returns err from every write.
type failingBooks struct {
	repository.BookRepository
	err error
}

func (f failingBooks) Create(context.Context, model.Book) (model.Book, error) {
	return model.Book{}, f.err
}

func (f failingBooks) Delete(context.Context, int) error { return f.err }

// forms.js shows the plain-text answer to a refused delete, so it must tell the user
// what happened and what to do.
func TestDeleteBookExplainsARefusal(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantCode int
		wantText string
	}{
		{"a copy is on loan", repository.ErrConflict, http.StatusConflict, "A copy of this book is on loan."},
		{"deleted by someone else", repository.ErrNotFound, http.StatusNotFound, "This book is already deleted."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := NewHandler(failingBooks{err: tt.err})
			req := httptest.NewRequest(http.MethodDelete, "/books/1", nil)
			req.SetPathValue("id", "1")
			req.Header.Set("HX-Request", "true")
			res := httptest.NewRecorder()

			h.DeleteBook(res, req)

			if res.Code != tt.wantCode || !strings.HasPrefix(res.Body.String(), tt.wantText) {
				t.Fatalf("got %d %q, want %d %q", res.Code, res.Body.String(), tt.wantCode, tt.wantText)
			}
			if ct := res.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
				t.Fatalf("Content-Type = %q, want text/plain", ct)
			}
		})
	}
}

// The repository is the last line of defense: a value it cannot store is a form error.
func TestCreateBookShowsValuesTheDatabaseRejects(t *testing.T) {
	h := NewHandler(failingBooks{err: repository.ErrInvalidValue})
	res := httptest.NewRecorder()

	h.CreateBook(res, postForm("/books", url.Values{"title": {"Dune"}, "isbn": {"1"}, "author": {"Frank Herbert"}, "category": {"SF"}}))

	if res.Code != http.StatusUnprocessableEntity || !strings.Contains(res.Body.String(), `value="Dune"`) {
		t.Fatalf("got %d, want 422 with the submitted form: %s", res.Code, res.Body.String())
	}
}

// PostgreSQL rejects a null character and invalid UTF-8 with an error, so the search
// must not pass them on.
func TestSearchDropsBytesThePostgresTextTypeRejects(t *testing.T) {
	for _, target := range []string{"/books?q=du%00ne", "/books?q=du%FFne"} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		if got := searchQuery(req); got != "dune" {
			t.Errorf("searchQuery(%s) = %q, want %q", target, got, "dune")
		}
	}
}
