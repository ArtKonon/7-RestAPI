package web

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"libratrack/internal/model"
	"libratrack/internal/repository"
	"libratrack/web/templates"
)

// BooksPage handles GET /books?q=&page=. The search matches title, author and category.
func (h *Handler) BooksPage(c *gin.Context) {
	list := readList(c, "/books")
	books, err := h.Store.Books(c.Request.Context(), repository.BookFilter{
		Search: list.Query, Offset: offset(list), Limit: pageSize + 1,
	})
	sendList(c, list, books, err, templates.BooksPage)
}

// NewBookPage handles GET /books/new.
func (h *Handler) NewBookPage(c *gin.Context) {
	sendBookForm(c, templates.BookForm{Status: model.BookStatusAvailable}, nil)
}

// CreateBook handles POST /books. A refused form is shown again with the reason.
func (h *Handler) CreateBook(c *gin.Context) {
	form := readBookForm(c)
	book, err := h.Store.CreateBook(c.Request.Context(), applyBookForm(model.Book{}, form))
	if err != nil {
		sendBookForm(c, form, err)
		return
	}
	h.openBook(c, book.ID)
}

// EditBookPage handles GET /books/{id}/edit.
func (h *Handler) EditBookPage(c *gin.Context) {
	book, err := h.Store.Book(c.Request.Context(), pathID(c))
	if err != nil {
		sendError(c, err)
		return
	}
	sendBookForm(c, templates.BookForm{
		ID:       book.ID,
		Title:    book.Title,
		ISBN:     book.ISBN,
		Authors:  authorLines(book),
		Category: book.Category.Name,
		Status:   book.Status,
		Price:    book.PriceText(),
	}, nil)
}

// UpdateBook handles POST /books/{id}. Fields the form does not show (published year,
// description) keep their stored values.
func (h *Handler) UpdateBook(c *gin.Context) {
	form := readBookForm(c)
	book, err := h.Store.Book(c.Request.Context(), form.ID)
	if err == nil {
		_, err = h.Store.UpdateBook(c.Request.Context(), form.ID, applyBookForm(book, form))
	}
	if err != nil {
		sendBookForm(c, form, err)
		return
	}
	h.openBook(c, form.ID)
}

// DeleteBook handles DELETE /books/{id}. htmx puts the empty answer in the place of the
// table row.
func (h *Handler) DeleteBook(c *gin.Context) {
	err := h.Store.DeleteBook(c.Request.Context(), pathID(c))
	if errors.Is(err, repository.ErrNotFound) {
		// The user still sees the row, so "Book not found." would be confusing.
		c.String(http.StatusNotFound, "This book is already deleted. Reload the page.")
		return
	}
	if err != nil {
		sendError(c, err)
		return
	}
	c.Status(http.StatusOK)
}

// openBook opens the page of the list that shows a saved book.
func (h *Handler) openBook(c *gin.Context, id int) {
	position, err := h.Store.BookPosition(c.Request.Context(), id)
	openRow(c, "/books", templates.BookRowID(id), position, err)
}

// sendBookForm shows the form. err is the reason why it was not saved, or nil before the
// first submit.
func sendBookForm(c *gin.Context, form templates.BookForm, err error) {
	problem, status := explain(c, err)
	render(c, status, templates.BookFormPage(form, problem, viewer(c)))
}

// readBookForm reads the submitted form as the user typed it; the store checks the values.
func readBookForm(c *gin.Context) templates.BookForm {
	return templates.BookForm{
		ID:       pathID(c), // 0 for a new book: its address has no id
		Title:    c.PostForm("title"),
		ISBN:     c.PostForm("isbn"),
		Authors:  strings.ReplaceAll(c.PostForm("author"), "\r\n", "\n"), // browsers send CRLF
		Category: c.PostForm("category"),
		Status:   c.PostForm("status"),
		Price:    c.PostForm("price"),
	}
}

// applyBookForm returns book with the values of the form. The category and the authors
// keep their records while the text of the field is the same. Otherwise they get names,
// and the store finds or creates the records.
func applyBookForm(book model.Book, form templates.BookForm) model.Book {
	book.Title, book.ISBN, book.Status = form.Title, form.ISBN, form.Status
	book.Price = parsePrice(form.Price)
	if form.Category != book.Category.Name {
		book.CategoryID, book.Category = 0, model.Category{Name: form.Category}
	}
	if form.Authors != authorLines(book) {
		book.Authors = parseAuthors(form.Authors, book.Authors)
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
