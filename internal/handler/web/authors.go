package web

import (
	"log"
	"net/http"

	"libratrack/internal/model"
	"libratrack/internal/repository"
	pages "libratrack/web/templates/pages"
)

// booksPerAuthor is the number of titles in a row of the author list.
const booksPerAuthor = 10

// AuthorsPage handles GET /authors?q=&page=. It lists the authors who have books. The
// search matches the name, the bio and the book titles.
func (h *Handler) AuthorsPage(w http.ResponseWriter, r *http.Request) {
	list := parseListRequest(r, "/authors")
	authors, err := h.Store.AuthorsWithBooks(r.Context(), repository.AuthorFilter{
		Search: list.query, Offset: list.offset(), Limit: pageSize + 1,
		BookLimit: booksPerAuthor + 1, // the extra book tells that there are more
	})
	if err != nil {
		sendError(w, err)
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
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	author, err := h.Store.Author(r.Context(), id)
	if err != nil {
		sendError(w, err)
		return
	}
	h.renderAuthorForm(w, r, pages.AuthorForm{ID: id, Name: author.FullName, Bio: bioText(author)}, nil)
}

// UpdateAuthor handles POST /authors/{id}: it changes the name and the bio of one
// author. A refused form is shown again with the reason.
func (h *Handler) UpdateAuthor(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok || !parseForm(w, r) {
		return
	}
	form := pages.AuthorForm{ID: id, Name: r.FormValue("name"), Bio: r.FormValue("bio")}
	if err := h.Store.UpdateAuthor(r.Context(), id, model.Author{FullName: form.Name, Bio: &form.Bio}); err != nil {
		h.renderAuthorForm(w, r, form, err)
		return
	}

	position, err := h.Store.AuthorPosition(r.Context(), id)
	if err != nil {
		log.Printf("web: position of author %d: %v", id, err) // the author is saved, so open page 1
	}
	http.Redirect(w, r, rowAddress("/authors", pages.AuthorRowID(id), position), http.StatusSeeOther)
}

// renderAuthorForm shows the form. err is the reason why the store refused it, or nil
// before the first submit.
func (h *Handler) renderAuthorForm(w http.ResponseWriter, r *http.Request, form pages.AuthorForm, err error) {
	message, status := explain(err)
	if status == http.StatusInternalServerError {
		http.Error(w, message, status)
		return
	}
	form.Error = message
	viewer := h.viewer(r)
	h.renderPage(w, r, pages.AuthorEditPage(form, viewer), pages.AuthorEditContent(form, viewer), status)
}

// bioText returns the stored biography, or "" when there is none.
func bioText(author model.Author) string {
	if author.Bio == nil {
		return ""
	}
	return *author.Bio
}
