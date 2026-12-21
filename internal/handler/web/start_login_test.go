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

func TestStartPageIncludesHTMXIntroAndClock(t *testing.T) {
	h := NewHandler(nil)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	res := httptest.NewRecorder()

	h.StartPage(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", res.Code)
	}
	body := res.Body.String()
	if !strings.Contains(body, "HTMX") {
		t.Fatal("expected start page to mention HTMX")
	}
	if !strings.Contains(body, "every 2s") {
		t.Fatal("expected start page to include a 2-second htmx clock")
	}
}

func TestAuthorsPageUsesStoredBioAndSearch(t *testing.T) {
	repo := repository.NewInMemoryBookRepository()
	bio := "This is the actual author bio from the database."
	mustCreate(t, repo, model.Book{
		Title:    "The Hound of the Baskervilles",
		ISBN:     "978-1-2345-6789-0",
		Category: model.Category{Name: "Classics"},
		Authors:  []model.Author{{FullName: "Arthur Conan Doyle", Bio: &bio}},
	})

	h := NewHandler(repo)
	res := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/authors?q=conan", nil)

	h.AuthorsPage(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", res.Code)
	}
	body := res.Body.String()
	if !strings.Contains(body, "This is the actual author bio from the database.") {
		t.Fatalf("expected stored author bio in page, got %s", body)
	}
	if !strings.Contains(body, "Arthur Conan Doyle") {
		t.Fatalf("expected author name in page, got %s", body)
	}
	if !strings.Contains(body, "value=\"conan\"") {
		t.Fatalf("expected authors search query preserved in form, got %s", body)
	}
}

func TestUpdateAuthorPropagatesToBooks(t *testing.T) {
	repo := repository.NewInMemoryBookRepository()
	bio := "Original bio."
	book := model.Book{
		Title:    "The Hound of the Baskervilles",
		ISBN:     "978-1-2345-6789-0",
		Category: model.Category{Name: "Classics"},
		Authors:  []model.Author{{FullName: "Arthur Conan Doyle", Bio: &bio}},
	}
	mustCreate(t, repo, book)

	h := NewHandler(repo)
	res := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/authors/Arthur%20Conan%20Doyle", strings.NewReader("old_name=Arthur+Conan+Doyle&name=Sir+Arthur+Conan+Doyle&bio=Updated+bio."))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetPathValue("name", "Arthur Conan Doyle")

	h.UpdateAuthor(res, req)
	if res.Code != http.StatusSeeOther {
		t.Fatalf("expected redirect 303, got %d", res.Code)
	}
	updated, err := repo.GetByID(context.Background(), 1)
	if err != nil {
		t.Fatalf("expected book to exist: %v", err)
	}
	if len(updated.Authors) != 1 || updated.Authors[0].FullName != "Sir Arthur Conan Doyle" {
		t.Fatalf("expected author name updated in book, got %#v", updated.Authors)
	}
	if updated.Authors[0].Bio == nil || *updated.Authors[0].Bio != "Updated bio." {
		t.Fatalf("expected author bio updated in book, got %#v", updated.Authors[0].Bio)
	}
}

func TestAuthorsPageDoesNotExposeCreateActionsOrPublishedWarning(t *testing.T) {
	repo := repository.NewInMemoryBookRepository()
	book := model.Book{
		Title:    "The Hound of the Baskervilles",
		ISBN:     "978-1-2345-6789-0",
		Category: model.Category{Name: "Classics"},
		Authors:  []model.Author{{FullName: "Arthur Conan Doyle", Bio: stringPtr("A classic author.")}},
	}
	mustCreate(t, repo, book)

	h := NewHandler(repo)
	res := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/authors", nil)

	h.AuthorsPage(res, req)
	body := res.Body.String()
	if strings.Contains(body, "Create author") {
		t.Fatalf("authors page should not expose create author action, got: %s", body)
	}
	if strings.Contains(body, "This author is published.") {
		t.Fatalf("authors page should not expose published warning, got: %s", body)
	}
	if strings.Contains(body, "/books/") && strings.Contains(body, "Edit") {
		t.Fatalf("authors page should not expose book edit links, got: %s", body)
	}
}

func stringPtr(s string) *string {
	return &s
}

func TestUpdateUnknownAuthorReturns404(t *testing.T) {
	h := NewHandler(repository.NewInMemoryBookRepository())
	res := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/authors/Nobody", strings.NewReader("old_name=Nobody&name=Somebody"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	h.UpdateAuthor(res, req)
	if res.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for an unknown author, got %d", res.Code)
	}
}

// Saving the form of an author without a biography must not store a placeholder.
func TestEditAuthorShowsTheStoredBioOnly(t *testing.T) {
	repo := repository.NewInMemoryBookRepository()
	mustCreate(t, repo, model.Book{Title: "Dune", ISBN: "1", Category: model.Category{Name: "SF"}, Authors: []model.Author{{FullName: "Frank Herbert"}}})
	h := NewHandler(repo)

	req := httptest.NewRequest(http.MethodGet, "/authors/Frank%20Herbert/edit", nil)
	req.SetPathValue("name", "Frank Herbert")
	res := httptest.NewRecorder()
	h.EditAuthorPage(res, req)
	if !strings.Contains(res.Body.String(), `rows="6"></textarea>`) {
		t.Fatalf("the bio field of an author without a bio must be empty, got: %s", res.Body.String())
	}

	list := httptest.NewRecorder()
	h.AuthorsPage(list, httptest.NewRequest(http.MethodGet, "/authors", nil))
	if !strings.Contains(list.Body.String(), "No biography yet.") {
		t.Fatalf("the author list must say that the bio is missing, got: %s", list.Body.String())
	}
}

func TestUpdateAuthorRejectsTextTheDatabaseCannotStore(t *testing.T) {
	tests := map[string]url.Values{
		"long name":          {"old_name": {"Frank Herbert"}, "name": {strings.Repeat("x", 256)}},
		"null character":     {"old_name": {"Frank Herbert"}, "name": {"Frank\x00Herbert"}},
		"null character bio": {"old_name": {"Frank Herbert"}, "name": {"Frank Herbert"}, "bio": {"a\x00b"}},
	}
	for name, form := range tests {
		t.Run(name, func(t *testing.T) {
			repo := repository.NewInMemoryBookRepository()
			mustCreate(t, repo, model.Book{Title: "Dune", ISBN: "1", Category: model.Category{Name: "SF"}, Authors: []model.Author{{FullName: "Frank Herbert"}}})
			res := httptest.NewRecorder()

			NewHandler(repo).UpdateAuthor(res, postForm("/authors/Frank%20Herbert", form))

			if res.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422", res.Code)
			}
			if book, _ := repo.GetByID(context.Background(), 1); book.Authors[0].FullName != "Frank Herbert" || book.Authors[0].Bio != nil {
				t.Fatalf("a rejected form must change nothing, got %+v", book.Authors[0])
			}
		})
	}
}
