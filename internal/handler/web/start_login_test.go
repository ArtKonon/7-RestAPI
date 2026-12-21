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
	res := submitForm(h.UpdateAuthor, "/authors/1", 1, url.Values{"name": {"Sir Arthur Conan Doyle"}, "bio": {"Updated bio."}})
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

// Saving the form of an author without a biography must not store a placeholder.
func TestEditAuthorShowsTheStoredBioOnly(t *testing.T) {
	repo := repository.NewInMemoryBookRepository()
	mustCreate(t, repo, model.Book{Title: "Dune", ISBN: "1", Category: model.Category{Name: "SF"}, Authors: []model.Author{{FullName: "Frank Herbert"}}})
	h := NewHandler(repo)

	res := openPage(h.EditAuthorPage, "/authors/1/edit", 1)
	if !strings.Contains(res.Body.String(), `rows="6"></textarea>`) {
		t.Fatalf("the bio field of an author without a bio must be empty, got: %s", res.Body.String())
	}

	list := httptest.NewRecorder()
	h.AuthorsPage(list, httptest.NewRequest(http.MethodGet, "/authors", nil))
	if !strings.Contains(list.Body.String(), "No biography yet.") {
		t.Fatalf("the author list must say that the bio is missing, got: %s", list.Body.String())
	}
}

// A rejected form comes back with the error and the submitted text, and changes nothing.
func TestUpdateAuthorRejectsInvalidFormAndKeepsInput(t *testing.T) {
	tests := []struct {
		name    string
		form    url.Values
		wantErr string
	}{
		{name: "no name", form: url.Values{"name": {" "}, "bio": {"Wrote Dune."}}, wantErr: "Name is required."},
		{name: "long name", form: url.Values{"name": {strings.Repeat("x", 256)}, "bio": {"Wrote Dune."}}, wantErr: "Name must be at most 255 characters long."},
		{name: "null character in the name", form: url.Values{"name": {"Frank\x00Herbert"}, "bio": {"Wrote Dune."}}, wantErr: "Name must not contain a null character."},
		{name: "null character in the bio", form: url.Values{"name": {"Frank Herbert"}, "bio": {"Wrote Dune.\x00"}}, wantErr: "Bio must not contain a null character."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := repository.NewInMemoryBookRepository()
			mustCreate(t, repo, model.Book{Title: "Dune", ISBN: "1", Category: model.Category{Name: "SF"}, Authors: []model.Author{{FullName: "Frank Herbert"}}})

			res := submitForm(NewHandler(repo).UpdateAuthor, "/authors/1", 1, tt.form)

			if res.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422", res.Code)
			}
			for _, want := range []string{tt.wantErr, "Wrote Dune.", `action="/authors/1"`} {
				if !strings.Contains(res.Body.String(), want) {
					t.Fatalf("the form has no %q: %s", want, res.Body.String())
				}
			}
			if book, _ := repo.GetByID(context.Background(), 1); book.Authors[0].FullName != "Frank Herbert" || book.Authors[0].Bio != nil {
				t.Fatalf("a rejected form must change nothing, got %+v", book.Authors[0])
			}
		})
	}
}
