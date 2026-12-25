package web

import (
	"errors"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"

	"libratrack/internal/model"
	"libratrack/internal/repository"
	pages "libratrack/web/templates/pages"
	"libratrack/web/templates/partials"
)

// ListBooksPage handles GET /books?q=&page=. The search matches title, author and category.
func (h *Handler) ListBooksPage(w http.ResponseWriter, r *http.Request) {
	list := parseListRequest(r, "/books")
	books, err := h.Store.Books(r.Context(), repository.BookFilter{
		Search: list.query, Offset: list.offset(), Limit: pageSize + 1,
	})
	if err != nil {
		sendError(w, err)
		return
	}
	if len(books) == 0 && list.page > 1 {
		http.Redirect(w, r, list.address(1), http.StatusSeeOther)
		return
	}
	books, pager := cutPage(books, list)
	items := make([]partials.BookItem, 0, len(books))
	for _, book := range books {
		items = append(items, toBookItem(book))
	}
	viewer := h.viewer(r)
	h.renderPage(w, r, pages.BooksPage(items, viewer, list.query, pager), pages.BooksContent(items, viewer, list.query, pager), http.StatusOK)
}

// NewBookPage handles GET /books/new.
func (h *Handler) NewBookPage(w http.ResponseWriter, r *http.Request) {
	h.renderBookForm(w, r, partials.BookForm{Status: model.BookStatusAvailable}, nil)
}

// CreateBook handles POST /books. A refused form is shown again with the reason.
func (h *Handler) CreateBook(w http.ResponseWriter, r *http.Request) {
	if !parseForm(w, r) {
		return
	}
	form := parseBookForm(r)
	book, err := h.Store.CreateBook(r.Context(), applyBookForm(model.Book{}, form))
	if err != nil {
		h.renderBookForm(w, r, form, err)
		return
	}
	h.redirectToBook(w, r, book.ID)
}

// EditBookPage handles GET /books/{id}/edit.
func (h *Handler) EditBookPage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	book, err := h.Store.Book(r.Context(), id)
	if err != nil {
		sendError(w, err)
		return
	}
	h.renderBookForm(w, r, partials.BookForm{
		ID:       id,
		Title:    book.Title,
		ISBN:     book.ISBN,
		Author:   authorLines(book),
		Category: book.Category.Name,
		Status:   book.Status,
		Price:    formatPrice(book.Price),
	}, nil)
}

// UpdateBook handles POST /books/{id}. Fields the form does not show (published year,
// description) keep their stored values.
func (h *Handler) UpdateBook(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok || !parseForm(w, r) {
		return
	}
	book, err := h.Store.Book(r.Context(), id)
	if err != nil {
		sendError(w, err)
		return
	}
	form := parseBookForm(r)
	form.ID = id
	if _, err := h.Store.UpdateBook(r.Context(), id, applyBookForm(book, form)); err != nil {
		h.renderBookForm(w, r, form, err)
		return
	}
	h.redirectToBook(w, r, id)
}

// redirectToBook opens the page of the list that shows a saved book.
func (h *Handler) redirectToBook(w http.ResponseWriter, r *http.Request, id int) {
	position, err := h.Store.BookPosition(r.Context(), id)
	if err != nil {
		log.Printf("web: position of book %d: %v", id, err) // the book is saved, so open page 1
	}
	http.Redirect(w, r, rowAddress("/books", partials.BookRowID(id), position), http.StatusSeeOther)
}

// DeleteBook handles DELETE /books/{id}. htmx removes the table row on 200.
func (h *Handler) DeleteBook(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	err := h.Store.DeleteBook(r.Context(), id)
	if errors.Is(err, repository.ErrNotFound) {
		// The user still sees the row, so "Book not found." would be confusing.
		http.Error(w, "This book is already deleted. Reload the page.", http.StatusNotFound)
		return
	}
	if err != nil {
		sendError(w, err)
		return
	}
	if isHTMX(r) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, "/books", http.StatusSeeOther)
}

// renderBookForm shows the form of a stored book, or of a new one when the form has no
// id. err is the reason why the store refused the form, or nil before the first submit.
func (h *Handler) renderBookForm(w http.ResponseWriter, r *http.Request, form partials.BookForm, err error) {
	message, status := explain(err)
	if status == http.StatusInternalServerError {
		http.Error(w, message, status)
		return
	}
	form.Error = message
	title := "Create book"
	form.Action = "/books"
	if form.ID > 0 {
		title, form.Action = "Edit book", "/books/"+strconv.Itoa(form.ID)
	}
	viewer := h.viewer(r)
	h.renderPage(w, r, pages.BookFormPage(form, title, viewer), pages.BookFormContent(form, title, viewer), status)
}

// parseBookForm reads the submitted form as the user typed it; the store checks the values.
func parseBookForm(r *http.Request) partials.BookForm {
	return partials.BookForm{
		Title:    r.FormValue("title"),
		ISBN:     r.FormValue("isbn"),
		Author:   strings.ReplaceAll(r.FormValue("author"), "\r\n", "\n"), // browsers send CRLF
		Category: r.FormValue("category"),
		Status:   r.FormValue("status"),
		Price:    r.FormValue("price"),
	}
}

// applyBookForm returns book with the values of the form. The category and the authors
// keep their records while the text of the field is the same. Otherwise they get names,
// and the store finds or creates the records.
func applyBookForm(book model.Book, form partials.BookForm) model.Book {
	book.Title, book.ISBN, book.Status = form.Title, form.ISBN, form.Status
	book.Price = parsePrice(form.Price)
	if form.Category != book.Category.Name {
		book.CategoryID, book.Category = 0, model.Category{Name: form.Category}
	}
	if form.Author != authorLines(book) {
		book.Authors = parseAuthors(form.Author, book.Authors)
	}
	return book
}

// authorLines returns the author names as the form shows them: one on each line. A comma
// cannot separate them, because it is a normal part of a name ("King, Stephen").
func authorLines(book model.Book) string {
	names := make([]string, 0, len(book.Authors))
	for _, author := range book.Authors {
		names = append(names, author.FullName)
	}
	return strings.Join(names, "\n")
}

// parseAuthors returns the author on each line of text. One who is in current already
// keeps the record: a lookup by name could find another author of that name.
func parseAuthors(text string, current []model.Author) []model.Author {
	byName := map[string][]model.Author{}
	for _, author := range current {
		byName[author.FullName] = append(byName[author.FullName], author)
	}
	var authors []model.Author
	for line := range strings.Lines(text) {
		author := model.Author{FullName: strings.TrimSpace(line)}
		if author.FullName == "" {
			continue
		}
		if same := byName[author.FullName]; len(same) > 0 {
			author, byName[author.FullName] = same[0], same[1:]
		}
		authors = append(authors, author)
	}
	return authors
}

func toBookItem(book model.Book) partials.BookItem {
	return partials.BookItem{
		ID:       book.ID,
		Title:    book.Title,
		ISBN:     book.ISBN,
		Author:   book.AuthorNames(),
		Category: book.Category.Name,
		Status:   book.Status,
		Price:    formatPrice(book.Price),
	}
}

// parsePrice reads the optional price. A text that is not a number becomes NaN, which the
// store refuses with the rule for prices.
func parsePrice(raw string) *float64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	price, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		price = math.NaN()
	}
	return &price
}

func formatPrice(price *float64) string {
	if price == nil {
		return ""
	}
	return strconv.FormatFloat(*price, 'f', 2, 64)
}
