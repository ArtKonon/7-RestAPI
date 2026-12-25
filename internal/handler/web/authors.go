package web

import (
	"errors"
	"log"
	"net/http"
	"strings"

	"libratrack/internal/model"
	"libratrack/internal/repository"
	"libratrack/internal/validate"
	pages "libratrack/web/templates/pages"
)

// booksPerAuthor is the number of titles in a row of the author list.
const booksPerAuthor = 10

// AuthorsPage handles GET /authors?q=&page=. It lists the authors who have books. The
// search matches the name, the bio and the book titles.
func (h *Handler) AuthorsPage(w http.ResponseWriter, r *http.Request) {
	list := parseListRequest(r, "/authors")
	authors, err := h.Authors.ListWithBooks(r.Context(), repository.AuthorFilter{
		Search: list.query, Offset: list.offset(), Limit: pageSize + 1,
		BookLimit: booksPerAuthor + 1, // the extra book tells that there are more
	})
	if err != nil {
		serverError(w, err)
		return
	}
	if len(authors) == 0 && list.page > 1 {
		http.Redirect(w, r, list.address(1), http.StatusSeeOther)
		return
	}
	authors, pager := cutPage(authors, list)
	cards := make([]pages.AuthorCard, 0, len(authors))
	for _, author := range authors {
		cards = append(cards, toAuthorCard(author))
	}
	viewer := h.viewer(r)
	h.renderPage(w, r, pages.AuthorsPage(cards, viewer, list.query, pager), pages.AuthorsContent(cards, viewer, list.query, pager), http.StatusOK)
}

func toAuthorCard(author model.Author) pages.AuthorCard {
	card := pages.AuthorCard{ID: author.ID, Name: author.FullName, Bio: bioText(author)}
	for i, book := range author.Books {
		if i == booksPerAuthor {
			card.AllBooks = listRequest{path: "/books", query: author.FullName}.address(1)
			break
		}
		card.Books = append(card.Books, book.Title)
	}
	return card
}

// EditAuthorPage handles GET /authors/{id}/edit.
func (h *Handler) EditAuthorPage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.Error(w, "invalid author id", http.StatusBadRequest)
		return
	}
	author, err := h.Authors.GetByID(r.Context(), id)
	if errors.Is(err, repository.ErrNotFound) {
		http.Error(w, "author not found", http.StatusNotFound)
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	h.renderAuthorForm(w, r, pages.AuthorForm{ID: id, Name: author.FullName, Bio: bioText(author)}, http.StatusOK)
}

// UpdateAuthor handles POST /authors/{id}: it changes the name and the bio of one
// author. An invalid form is shown again with the error.
func (h *Handler) UpdateAuthor(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.Error(w, "invalid author id", http.StatusBadRequest)
		return
	}
	if !parseForm(w, r) {
		return
	}
	form := parseAuthorForm(r)
	form.ID = id
	if form.Error != "" {
		h.renderAuthorForm(w, r, form, http.StatusUnprocessableEntity)
		return
	}

	err := h.Authors.Update(r.Context(), id, form.Name, &form.Bio)
	switch {
	case errors.Is(err, repository.ErrNotFound):
		http.Error(w, "author not found", http.StatusNotFound)
		return
	case errors.Is(err, repository.ErrInvalidValue):
		form.Error = invalidValueMessage
		h.renderAuthorForm(w, r, form, http.StatusUnprocessableEntity)
		return
	case err != nil:
		serverError(w, err)
		return
	}

	position, err := h.Authors.Position(r.Context(), id)
	if err != nil {
		log.Printf("web: position of author %d: %v", id, err) // the author is saved, so open page 1
	}
	http.Redirect(w, r, rowAddress("/authors", pages.AuthorRowID(id), position), http.StatusSeeOther)
}

func (h *Handler) renderAuthorForm(w http.ResponseWriter, r *http.Request, form pages.AuthorForm, status int) {
	viewer := h.viewer(r)
	h.renderPage(w, r, pages.AuthorEditPage(form, viewer), pages.AuthorEditContent(form, viewer), status)
}

// parseAuthorForm reads the submitted form. Form.Error describes the first problem.
func parseAuthorForm(r *http.Request) pages.AuthorForm {
	form := pages.AuthorForm{
		Name: strings.TrimSpace(r.FormValue("name")),
		Bio:  strings.TrimSpace(r.FormValue("bio")),
	}
	if form.Name == "" {
		form.Error = "Name is required."
	} else if err := validate.Text(form.Name, validate.MaxNameLength); err != nil {
		form.Error = "Name " + err.Error() + "."
	} else if err := validate.Text(form.Bio, 0); err != nil {
		form.Error = "Bio " + err.Error() + "."
	}
	return form
}

// bioText returns the stored biography, or "" when there is none.
func bioText(author model.Author) string {
	if author.Bio == nil {
		return ""
	}
	return strings.TrimSpace(*author.Bio)
}
