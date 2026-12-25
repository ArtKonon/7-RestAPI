package web

import (
	"errors"
	"log"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"libratrack/internal/model"
	"libratrack/internal/repository"
	"libratrack/internal/validate"
	pages "libratrack/web/templates/pages"
	"libratrack/web/templates/partials"
)

// ListBooksPage handles GET /books?q=&page=. The search matches title, author and category.
func (h *Handler) ListBooksPage(w http.ResponseWriter, r *http.Request) {
	list := parseListRequest(r, "/books")
	books, err := h.Books.List(r.Context(), repository.BookFilter{
		Search: list.query, Offset: list.offset(), Limit: pageSize + 1,
	})
	if err != nil {
		serverError(w, err)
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
	h.renderBookForm(w, r, partials.BookForm{Action: "/books", Status: model.BookStatusAvailable}, "Create book", http.StatusOK)
}

// CreateBook handles POST /books. An invalid form is shown again with the error.
func (h *Handler) CreateBook(w http.ResponseWriter, r *http.Request) {
	if !parseForm(w, r) {
		return
	}
	form := parseBookForm(r)
	form.Action = "/books"
	if form.Error != "" {
		h.renderBookForm(w, r, form, "Create book", http.StatusUnprocessableEntity)
		return
	}
	book, err := h.Books.Create(r.Context(), newBookFromForm(form))
	if err != nil {
		h.renderBookFormError(w, r, form, "Create book", err)
		return
	}
	h.redirectToBook(w, r, book.ID)
}

// EditBookPage handles GET /books/{id}/edit.
func (h *Handler) EditBookPage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.Error(w, "invalid book id", http.StatusBadRequest)
		return
	}
	book, err := h.Books.GetByID(r.Context(), id)
	if errors.Is(err, repository.ErrNotFound) {
		http.Error(w, "book not found", http.StatusNotFound)
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	h.renderBookForm(w, r, toBookForm(book), "Edit book", http.StatusOK)
}

// UpdateBook handles POST /books/{id}. Fields the form does not show (published year,
// description) keep their stored values.
func (h *Handler) UpdateBook(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.Error(w, "invalid book id", http.StatusBadRequest)
		return
	}
	if !parseForm(w, r) {
		return
	}
	ctx := r.Context()
	book, err := h.Books.GetByID(ctx, id)
	if errors.Is(err, repository.ErrNotFound) {
		http.Error(w, "book not found", http.StatusNotFound)
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}

	form := parseBookForm(r)
	form.ID, form.Action = id, "/books/"+strconv.Itoa(id)
	if form.Error != "" {
		h.renderBookForm(w, r, form, "Edit book", http.StatusUnprocessableEntity)
		return
	}
	applyBookForm(&book, form)
	if _, err := h.Books.Update(ctx, id, book); err != nil {
		h.renderBookFormError(w, r, form, "Edit book", err)
		return
	}
	h.redirectToBook(w, r, id)
}

// redirectToBook opens the page of the list that shows a saved book.
func (h *Handler) redirectToBook(w http.ResponseWriter, r *http.Request, id int) {
	position, err := h.Books.Position(r.Context(), id)
	if err != nil {
		log.Printf("web: position of book %d: %v", id, err) // the book is saved, so open page 1
	}
	http.Redirect(w, r, rowAddress("/books", partials.BookRowID(id), position), http.StatusSeeOther)
}

// DeleteBook handles DELETE /books/{id}. htmx removes the table row on 200.
func (h *Handler) DeleteBook(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		http.Error(w, "invalid book id", http.StatusBadRequest)
		return
	}
	err := h.Books.Delete(r.Context(), id)
	if errors.Is(err, repository.ErrNotFound) {
		http.Error(w, "This book is already deleted. Reload the page.", http.StatusNotFound)
		return
	}
	if errors.Is(err, repository.ErrConflict) {
		http.Error(w, "A copy of this book is on loan. Take it back before you delete the book.", http.StatusConflict)
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if isHTMX(r) {
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, "/books", http.StatusSeeOther)
}

func (h *Handler) renderBookForm(w http.ResponseWriter, r *http.Request, form partials.BookForm, title string, status int) {
	viewer := h.viewer(r)
	h.renderPage(w, r, pages.BookFormPage(form, title, viewer), pages.BookFormContent(form, title, viewer), status)
}

// renderBookFormError shows a repository error next to the submitted form.
func (h *Handler) renderBookFormError(w http.ResponseWriter, r *http.Request, form partials.BookForm, title string, err error) {
	switch {
	case errors.Is(err, repository.ErrConflict):
		form.Error = "A book with this ISBN already exists."
		h.renderBookForm(w, r, form, title, http.StatusConflict)
	case errors.Is(err, repository.ErrInvalidReference):
		form.Error = "Author and category are required."
		h.renderBookForm(w, r, form, title, http.StatusUnprocessableEntity)
	case errors.Is(err, repository.ErrInvalidValue):
		form.Error = invalidValueMessage
		h.renderBookForm(w, r, form, title, http.StatusUnprocessableEntity)
	case errors.Is(err, repository.ErrNotFound):
		http.Error(w, "book not found", http.StatusNotFound)
	default:
		serverError(w, err)
	}
}

// parseBookForm reads the submitted form. Form.Error describes the first problem.
func parseBookForm(r *http.Request) partials.BookForm {
	form := partials.BookForm{
		Title:    strings.TrimSpace(r.FormValue("title")),
		ISBN:     strings.TrimSpace(r.FormValue("isbn")),
		Author:   strings.Join(splitAuthors(r.FormValue("author")), "\n"),
		Category: strings.TrimSpace(r.FormValue("category")),
		Price:    strings.TrimSpace(r.FormValue("price")),
	}
	status, statusOK := normalizeBookStatus(r.FormValue("status"))
	form.Status = status
	_, priceOK := parsePrice(form.Price)

	switch {
	case form.Title == "":
		form.Error = "Title is required."
	case form.ISBN == "":
		form.Error = "ISBN is required."
	case form.Author == "":
		form.Error = "Author is required."
	case form.Category == "":
		form.Error = "Category is required."
	case !statusOK:
		form.Error = "Status must be Available, Checked out or Archived."
	case !priceOK:
		form.Error = "Price must be a number from 0 to 99999999.99."
	default:
		form.Error = textError(form)
	}
	return form
}

// textError returns the message for the first text of the form that does not fit its
// column, or "" when every text does.
func textError(form partials.BookForm) string {
	type field struct {
		label, value string
		maxLength    int
	}
	fields := []field{
		{"Title", form.Title, validate.MaxNameLength},
		{"ISBN", form.ISBN, validate.MaxISBNLength},
		{"Category", form.Category, validate.MaxNameLength},
	}
	for _, name := range splitAuthors(form.Author) {
		fields = append(fields, field{"Author name", name, validate.MaxNameLength})
	}
	for _, f := range fields {
		if err := validate.Text(f.value, f.maxLength); err != nil {
			return f.label + " " + err.Error() + "."
		}
	}
	return ""
}

func newBookFromForm(form partials.BookForm) model.Book {
	price, _ := parsePrice(form.Price)
	return model.Book{
		Title:    form.Title,
		ISBN:     form.ISBN,
		Status:   form.Status,
		Price:    price,
		Category: model.Category{Name: form.Category},
		Authors:  authorsByName(splitAuthors(form.Author)),
	}
}

// applyBookForm copies a valid form onto a stored book. The category and author
// records are replaced only when their names changed, so their ids are kept otherwise.
func applyBookForm(book *model.Book, form partials.BookForm) {
	book.Title = form.Title
	book.ISBN = form.ISBN
	book.Status = form.Status
	book.Price, _ = parsePrice(form.Price)
	if form.Category != book.Category.Name {
		book.CategoryID = 0
		book.Category = model.Category{Name: form.Category}
	}
	if form.Author != authorLines(*book) {
		book.Authors = replaceAuthors(book.Authors, splitAuthors(form.Author))
	}
}

// replaceAuthors returns the authors with the given names. An author who is in current
// already keeps the record: the lookup by name could find another author of that name.
func replaceAuthors(current []model.Author, names []string) []model.Author {
	authors := authorsByName(names)
	current = slices.Clone(current)
	for i, name := range names {
		if j := slices.IndexFunc(current, func(a model.Author) bool { return a.FullName == name }); j >= 0 {
			authors[i] = current[j]
			current = slices.Delete(current, j, j+1)
		}
	}
	return authors
}

func toBookForm(book model.Book) partials.BookForm {
	return partials.BookForm{
		ID:       book.ID,
		Title:    book.Title,
		ISBN:     book.ISBN,
		Author:   authorLines(book),
		Category: book.Category.Name,
		Status:   statusOrDefault(book.Status),
		Price:    formatPrice(book.Price),
		Action:   "/books/" + strconv.Itoa(book.ID),
	}
}

func toBookItem(book model.Book) partials.BookItem {
	return partials.BookItem{
		ID:       book.ID,
		Title:    book.Title,
		ISBN:     book.ISBN,
		Author:   book.AuthorNames(),
		Category: book.Category.Name,
		Status:   statusOrDefault(book.Status),
		Price:    formatPrice(book.Price),
	}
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

// splitAuthors returns the trimmed, non-empty lines of the author field.
func splitAuthors(raw string) []string {
	names := make([]string, 0, 1)
	for _, name := range strings.Split(raw, "\n") {
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func authorsByName(names []string) []model.Author {
	authors := make([]model.Author, 0, len(names))
	for _, name := range names {
		authors = append(authors, model.Author{FullName: name})
	}
	return authors
}

// normalizeBookStatus accepts the status values and "checked out"; empty means available.
func normalizeBookStatus(raw string) (string, bool) {
	value := strings.ToLower(strings.TrimSpace(raw))
	switch value {
	case "":
		return model.BookStatusAvailable, true
	case "checked out":
		return model.BookStatusCheckedOut, true
	}
	if model.IsValidBookStatus(value) {
		return value, true
	}
	return model.BookStatusAvailable, false
}

func statusOrDefault(status string) string {
	if status == "" {
		return model.BookStatusAvailable
	}
	return status
}

// parsePrice parses an optional price and rounds it to cents. Empty means no price.
func parsePrice(raw string) (*float64, bool) {
	if raw == "" {
		return nil, true
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > validate.MaxPrice {
		return nil, false
	}
	rounded := math.Round(value*100) / 100
	return &rounded, true
}

func formatPrice(price *float64) string {
	if price == nil {
		return ""
	}
	return strconv.FormatFloat(*price, 'f', 2, 64)
}
