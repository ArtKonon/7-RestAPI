package web

import (
	"net/http"
	"sort"
	"strconv"
	"strings"

	"libratrack/internal/model"
	"libratrack/internal/repository"
	"libratrack/internal/validate"
	pages "libratrack/web/templates/pages"
)

// AuthorsPage handles GET /authors?q=. Authors are collected from the books, so every
// listed author has at least one book.
func (h *Handler) AuthorsPage(w http.ResponseWriter, r *http.Request) {
	query := searchQuery(r)
	cards, err := h.authorCards(r)
	if err != nil {
		serverError(w, err)
		return
	}
	filtered := make([]pages.AuthorCard, 0, len(cards))
	for _, card := range cards {
		if matchesAuthorQuery(card, query) {
			filtered = append(filtered, card)
		}
	}
	viewer := h.viewer(r)
	h.renderPage(w, r, pages.AuthorsPage(filtered, viewer, query), pages.AuthorsContent(filtered, viewer, query), http.StatusOK)
}

// EditAuthorPage handles GET /authors/{name}/edit.
func (h *Handler) EditAuthorPage(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PathValue("name"))
	cards, err := h.authorCards(r)
	if err != nil {
		serverError(w, err)
		return
	}
	for _, card := range cards {
		if card.Name == name {
			viewer := h.viewer(r)
			h.renderPage(w, r, pages.AuthorEditPage(card, viewer), pages.AuthorEditContent(card, viewer), http.StatusOK)
			return
		}
	}
	http.NotFound(w, r)
}

// UpdateAuthor handles POST /authors/{name}: it renames the author and sets the bio.
// The hidden old_name field is preferred to the path, which may be encoded differently.
func (h *Handler) UpdateAuthor(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form data", http.StatusBadRequest)
		return
	}
	oldName := strings.TrimSpace(r.FormValue("old_name"))
	if oldName == "" {
		oldName = strings.TrimSpace(r.PathValue("name"))
	}
	newName := strings.TrimSpace(r.FormValue("name"))
	if oldName == "" || newName == "" {
		http.Error(w, "author name is required", http.StatusBadRequest)
		return
	}
	if err := validate.Text(newName, validate.MaxNameLength); err != nil {
		http.Error(w, "author name "+err.Error(), http.StatusUnprocessableEntity)
		return
	}

	var bio *string
	if value := strings.TrimSpace(r.FormValue("bio")); value != "" {
		if err := validate.Text(value, 0); err != nil {
			http.Error(w, "bio "+err.Error(), http.StatusUnprocessableEntity)
			return
		}
		bio = &value
	}
	changed, err := h.repo.RenameAuthor(r.Context(), oldName, newName, bio)
	if err != nil {
		serverError(w, err)
		return
	}
	if changed == 0 {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, "/authors", http.StatusSeeOther)
}

func (h *Handler) authorCards(r *http.Request) ([]pages.AuthorCard, error) {
	books, err := h.repo.List(r.Context(), repository.BookFilter{})
	if err != nil {
		return nil, err
	}
	return collectAuthorCards(books), nil
}

// collectAuthorCards groups books by author name, in order of first appearance.
func collectAuthorCards(books []model.Book) []pages.AuthorCard {
	byAuthor := make(map[string]*pages.AuthorCard)
	order := make([]string, 0)
	for _, book := range books {
		for _, author := range book.Authors {
			name := strings.TrimSpace(author.FullName)
			if name == "" {
				continue
			}
			card, exists := byAuthor[name]
			if !exists {
				card = &pages.AuthorCard{Name: name}
				byAuthor[name] = card
				order = append(order, name)
			}
			card.Books = append(card.Books, pages.AuthorBook{
				ID:    book.ID,
				Title: book.Title,
				URL:   "/books/" + strconv.Itoa(book.ID) + "/edit",
			})
			if author.Bio != nil && strings.TrimSpace(*author.Bio) != "" {
				card.Bio = strings.TrimSpace(*author.Bio)
			}
		}
	}

	cards := make([]pages.AuthorCard, 0, len(order))
	for _, name := range order {
		card := byAuthor[name]
		sort.Slice(card.Books, func(i, j int) bool { return card.Books[i].Title < card.Books[j].Title })
		cards = append(cards, *card)
	}
	return cards
}

func matchesAuthorQuery(card pages.AuthorCard, query string) bool {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return true
	}
	if strings.Contains(strings.ToLower(card.Name), needle) || strings.Contains(strings.ToLower(card.Bio), needle) {
		return true
	}
	for _, book := range card.Books {
		if strings.Contains(strings.ToLower(book.Title), needle) {
			return true
		}
	}
	return false
}
