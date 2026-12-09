package handler

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"libratrack/internal/apierror"
	"libratrack/internal/model"
	"libratrack/internal/repository"
)

// FlatBookHandler serves the course contract of /api/v1/books (docs/assignment.md): author and
// category are plain strings and the list is filtered with ?category=. app.NewRouter
// wires it to the in-memory repository.
type FlatBookHandler struct {
	books repository.BookRepository
}

// NewFlatBookHandler returns a handler backed by books.
func NewFlatBookHandler(books repository.BookRepository) *FlatBookHandler {
	return &FlatBookHandler{books: books}
}

// flatBookRequest uses pointers to tell a missing or null field from an empty one.
// A value of the wrong JSON type fails decoding.
type flatBookRequest struct {
	Title         *string `json:"title"`
	ISBN          *string `json:"isbn"`
	Author        *string `json:"author"`
	Category      *string `json:"category"`
	PublishedYear *int    `json:"published_year"`
	Description   *string `json:"description"`
}

// flatBookResponse always contains the optional fields, as null when they are not set.
type flatBookResponse struct {
	ID            int       `json:"id"`
	Title         string    `json:"title"`
	ISBN          string    `json:"isbn"`
	Author        string    `json:"author"`
	Category      string    `json:"category"`
	PublishedYear *int      `json:"published_year"`
	Description   *string   `json:"description"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func newFlatBookResponse(book model.Book) flatBookResponse {
	return flatBookResponse{
		ID:            book.ID,
		Title:         book.Title,
		ISBN:          book.ISBN,
		Author:        book.AuthorNames(),
		Category:      book.Category.Name,
		PublishedYear: book.PublishedYear,
		Description:   book.Description,
		CreatedAt:     book.CreatedAt.UTC(),
		UpdatedAt:     book.UpdatedAt.UTC(),
	}
}

// bind decodes and validates the body. Required strings are stored as sent; they only
// must not be blank. On failure it writes a 422 and returns false.
func (h *FlatBookHandler) bind(c *gin.Context) (model.Book, bool) {
	var req flatBookRequest
	if err := decodeJSON(c, &req); err != nil {
		validationError(c, "request body must be a JSON object with fields of the right types")
		return model.Book{}, false
	}
	required := []struct {
		name  string
		value *string
	}{
		{"title", req.Title}, {"isbn", req.ISBN}, {"author", req.Author}, {"category", req.Category},
	}
	for _, field := range required {
		if field.value == nil || strings.TrimSpace(*field.value) == "" {
			validationError(c, field.name+" is required and must be a non-empty string")
			return model.Book{}, false
		}
	}
	return model.Book{
		Title:         *req.Title,
		ISBN:          *req.ISBN,
		Authors:       []model.Author{{FullName: *req.Author}},
		Category:      model.Category{Name: *req.Category},
		PublishedYear: req.PublishedYear,
		Description:   req.Description,
	}, true
}

// Create handles POST /api/v1/books.
func (h *FlatBookHandler) Create(c *gin.Context) {
	book, ok := h.bind(c)
	if !ok {
		return
	}
	created, err := h.books.Create(c.Request.Context(), book)
	if err != nil {
		writeRepoError(c, err, errorMessages{})
		return
	}
	c.JSON(http.StatusCreated, newFlatBookResponse(created))
}

// Get handles GET /api/v1/books/{id}.
func (h *FlatBookHandler) Get(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		invalidIDError(c)
		return
	}
	book, err := h.books.GetByID(c.Request.Context(), id)
	if err != nil {
		writeRepoError(c, err, errorMessages{NotFound: "Book not found"})
		return
	}
	c.JSON(http.StatusOK, newFlatBookResponse(book))
}

// List handles GET /api/v1/books?page=&limit=&category=. An empty category means no filter.
func (h *FlatBookHandler) List(c *gin.Context) {
	window, ok := parsePagination(c)
	if !ok {
		apierror.Write(c, http.StatusBadRequest, apierror.CodeInvalidPagination, "page and limit must be integers >= 1")
		return
	}
	out := make([]flatBookResponse, 0)
	if window.Empty {
		c.JSON(http.StatusOK, out)
		return
	}
	books, err := h.books.List(c.Request.Context(), repository.BookFilter{
		Category: c.Query("category"),
		Offset:   window.Offset,
		Limit:    window.Limit,
	})
	if err != nil {
		writeRepoError(c, err, errorMessages{})
		return
	}
	for _, book := range books {
		out = append(out, newFlatBookResponse(book))
	}
	c.JSON(http.StatusOK, out)
}

// Update handles PUT /api/v1/books/{id}: a full replacement where omitted optional
// fields become null. Checks run in the order of the contract: id (400), body (422),
// existence (404). Status and price, which only the web catalog edits, are kept.
func (h *FlatBookHandler) Update(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		invalidIDError(c)
		return
	}
	book, ok := h.bind(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	existing, err := h.books.GetByID(ctx, id)
	if err != nil {
		writeRepoError(c, err, errorMessages{NotFound: "Book not found"})
		return
	}
	book.Status, book.Price = existing.Status, existing.Price

	updated, err := h.books.Update(ctx, id, book)
	if err != nil {
		writeRepoError(c, err, errorMessages{NotFound: "Book not found"})
		return
	}
	c.JSON(http.StatusOK, newFlatBookResponse(updated))
}

// Delete handles DELETE /api/v1/books/{id}.
func (h *FlatBookHandler) Delete(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		invalidIDError(c)
		return
	}
	if err := h.books.Delete(c.Request.Context(), id); err != nil {
		writeRepoError(c, err, errorMessages{NotFound: "Book not found"})
		return
	}
	c.Status(http.StatusNoContent)
}
