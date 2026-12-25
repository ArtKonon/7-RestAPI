package handler

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"libratrack/internal/apierror"
)

// FlatBookHandler serves the course contract of /api/v1/books (docs/assignment.md): author
// and category are plain strings, and the books are kept in memory. Only app.NewRouter uses
// it, for the course autotests; the server runs BookHandler on PostgreSQL.
//
// Every request holds the lock until its answer is written, so no request reads a book
// while another one changes it. That is the simplest safe rule, and it is fast enough for
// the tests.
type FlatBookHandler struct {
	mu     sync.RWMutex
	books  []flatBook // in id order: a new id is always the largest
	lastID int        // an id is not used again after a delete
}

// NewFlatBookHandler returns a handler with its own, empty storage.
func NewFlatBookHandler() *FlatBookHandler {
	return &FlatBookHandler{}
}

// flatFields is what a client sends. A missing or null text stays empty, so it is rejected
// like a blank one. The year and the description are optional: nil is null in the answer.
type flatFields struct {
	Title         string  `json:"title"`
	ISBN          string  `json:"isbn"`
	Author        string  `json:"author"`
	Category      string  `json:"category"`
	PublishedYear *int    `json:"published_year"`
	Description   *string `json:"description"`
}

type flatBook struct {
	ID int `json:"id"`
	flatFields
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// readFlatFields decodes and checks the body. The texts are stored as sent; only a blank
// one is rejected. On failure it writes a 422 and returns false.
func readFlatFields(c *gin.Context) (flatFields, bool) {
	var fields flatFields
	if err := decodeJSON(c, &fields); err != nil {
		validationError(c, "request body must be a JSON object with fields of the right types")
		return flatFields{}, false
	}
	for _, required := range []struct{ name, value string }{
		{"title", fields.Title}, {"isbn", fields.ISBN}, {"author", fields.Author}, {"category", fields.Category},
	} {
		if strings.TrimSpace(required.value) == "" {
			validationError(c, required.name+" is required and must be a non-empty string")
			return flatFields{}, false
		}
	}
	return fields, true
}

// find returns the index of a book. When there is none, it writes a 404 and returns false.
// The caller holds the lock.
func (h *FlatBookHandler) find(c *gin.Context, id int) (int, bool) {
	i := slices.IndexFunc(h.books, func(book flatBook) bool { return book.ID == id })
	if i < 0 {
		apierror.Write(c, http.StatusNotFound, apierror.CodeNotFound, "Book not found")
	}
	return i, i >= 0
}

// Create handles POST /api/v1/books.
func (h *FlatBookHandler) Create(c *gin.Context) {
	fields, ok := readFlatFields(c)
	if !ok {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.lastID++
	now := time.Now().UTC()
	book := flatBook{ID: h.lastID, flatFields: fields, CreatedAt: now, UpdatedAt: now}
	h.books = append(h.books, book)
	c.JSON(http.StatusCreated, book)
}

// Get handles GET /api/v1/books/{id}.
func (h *FlatBookHandler) Get(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		invalidIDError(c)
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	if i, ok := h.find(c, id); ok {
		c.JSON(http.StatusOK, h.books[i])
	}
}

// List handles GET /api/v1/books?page=&limit=&category=. An empty category means no filter.
func (h *FlatBookHandler) List(c *gin.Context) {
	window, ok := parsePagination(c)
	if !ok {
		invalidPaginationError(c)
		return
	}
	category := c.Query("category")
	h.mu.RLock()
	defer h.mu.RUnlock()
	matches := make([]flatBook, 0)
	for _, book := range h.books {
		if category == "" || book.Category == category {
			matches = append(matches, book)
		}
	}
	from := min(window.Offset, len(matches))
	if window.Empty {
		from = len(matches)
	}
	to := min(from+window.Limit, len(matches))
	c.JSON(http.StatusOK, matches[from:to])
}

// Update handles PUT /api/v1/books/{id}: a full replacement where omitted optional
// fields become null. Checks run in the order of the contract: id (400), body (422),
// existence (404).
func (h *FlatBookHandler) Update(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		invalidIDError(c)
		return
	}
	fields, ok := readFlatFields(c)
	if !ok {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if i, ok := h.find(c, id); ok {
		h.books[i].flatFields = fields
		h.books[i].UpdatedAt = time.Now().UTC()
		c.JSON(http.StatusOK, h.books[i])
	}
}

// Delete handles DELETE /api/v1/books/{id}.
func (h *FlatBookHandler) Delete(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		invalidIDError(c)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if i, ok := h.find(c, id); ok {
		h.books = slices.Delete(h.books, i, i+1)
		c.Status(http.StatusNoContent)
	}
}
