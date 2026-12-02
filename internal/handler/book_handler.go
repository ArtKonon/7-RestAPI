package handler

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"libratrack/internal/apierror"
	"libratrack/internal/model"
	"libratrack/internal/repository"
)

// maxPrice is the largest value of the NUMERIC(10, 2) price column.
const maxPrice = 99999999.99

// BookHandler serves /api/v1/books of the server: a book refers to its category and
// authors by id and the response embeds them.
type BookHandler struct {
	books repository.BookRepository
}

// NewBookHandler returns a handler backed by books.
func NewBookHandler(books repository.BookRepository) *BookHandler {
	return &BookHandler{books: books}
}

type bookRequest struct {
	Title         *string  `json:"title"`
	ISBN          *string  `json:"isbn"`
	CategoryID    *int     `json:"category_id"`
	AuthorIDs     []int    `json:"author_ids"`
	PublishedYear *int     `json:"published_year"`
	Description   *string  `json:"description"`
	Status        *string  `json:"status"`
	Price         *float64 `json:"price"`
}

type categoryRef struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type authorRef struct {
	ID       int    `json:"id"`
	FullName string `json:"full_name"`
}

type bookResponse struct {
	ID            int         `json:"id"`
	Title         string      `json:"title"`
	ISBN          string      `json:"isbn"`
	CategoryID    int         `json:"category_id"`
	Category      categoryRef `json:"category"`
	Authors       []authorRef `json:"authors"`
	PublishedYear *int        `json:"published_year"`
	Description   *string     `json:"description"`
	Status        string      `json:"status"`
	Price         *float64    `json:"price"`
	CreatedAt     time.Time   `json:"created_at"`
	UpdatedAt     time.Time   `json:"updated_at"`
}

func newBookResponse(book model.Book) bookResponse {
	authors := make([]authorRef, 0, len(book.Authors))
	for _, author := range book.Authors {
		authors = append(authors, authorRef{ID: author.ID, FullName: author.FullName})
	}
	return bookResponse{
		ID:            book.ID,
		Title:         book.Title,
		ISBN:          book.ISBN,
		CategoryID:    book.CategoryID,
		Category:      categoryRef{ID: book.Category.ID, Name: book.Category.Name},
		Authors:       authors,
		PublishedYear: book.PublishedYear,
		Description:   book.Description,
		Status:        book.Status,
		Price:         book.Price,
		CreatedAt:     book.CreatedAt.UTC(),
		UpdatedAt:     book.UpdatedAt.UTC(),
	}
}

// toBook validates the request and returns the book or a validation message.
func (r bookRequest) toBook() (model.Book, string) {
	title, ok := requiredString(r.Title)
	if !ok {
		return model.Book{}, "title is required"
	}
	isbn, ok := requiredString(r.ISBN)
	if !ok {
		return model.Book{}, "isbn is required"
	}
	if r.CategoryID == nil || *r.CategoryID <= 0 {
		return model.Book{}, "category_id must be a positive integer"
	}
	if len(r.AuthorIDs) == 0 {
		return model.Book{}, "author_ids must contain at least one author id"
	}
	authors := make([]model.Author, 0, len(r.AuthorIDs))
	for _, id := range r.AuthorIDs {
		if id <= 0 {
			return model.Book{}, "author_ids must contain positive integers"
		}
		authors = append(authors, model.Author{ID: id})
	}
	status := model.BookStatusAvailable
	if r.Status != nil {
		status = *r.Status
	}
	if !model.IsValidBookStatus(status) {
		return model.Book{}, "status must be one of available, checked_out, archived"
	}
	if r.Price != nil && (*r.Price < 0 || *r.Price > maxPrice) {
		return model.Book{}, "price must be between 0 and 99999999.99"
	}
	return model.Book{
		Title:         title,
		ISBN:          isbn,
		CategoryID:    *r.CategoryID,
		Authors:       authors,
		PublishedYear: r.PublishedYear,
		Description:   r.Description,
		Status:        status,
		Price:         r.Price,
	}, ""
}

func (h *BookHandler) bind(c *gin.Context) (model.Book, bool) {
	var req bookRequest
	if err := decodeJSON(c, &req); err != nil {
		validationError(c, "invalid request body")
		return model.Book{}, false
	}
	book, problem := req.toBook()
	if problem != "" {
		validationError(c, problem)
		return model.Book{}, false
	}
	return book, true
}

var bookMessages = errorMessages{
	NotFound:         "book not found",
	Conflict:         "a book with this isbn already exists",
	InvalidReference: "category or author does not exist",
}

// Create handles POST /api/v1/books.
func (h *BookHandler) Create(c *gin.Context) {
	book, ok := h.bind(c)
	if !ok {
		return
	}
	created, err := h.books.Create(c.Request.Context(), book)
	if err != nil {
		writeRepoError(c, err, bookMessages)
		return
	}
	c.JSON(http.StatusCreated, newBookResponse(created))
}

// Get handles GET /api/v1/books/{id}.
func (h *BookHandler) Get(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		invalidIDError(c)
		return
	}
	book, err := h.books.GetByID(c.Request.Context(), id)
	if err != nil {
		writeRepoError(c, err, bookMessages)
		return
	}
	c.JSON(http.StatusOK, newBookResponse(book))
}

// List handles GET /api/v1/books?page=&limit=&category_id=&category=.
func (h *BookHandler) List(c *gin.Context) {
	window, ok := parsePagination(c)
	if !ok {
		apierror.Write(c, http.StatusBadRequest, apierror.CodeInvalidPagination, "page and limit must be integers >= 1")
		return
	}
	filter := repository.BookFilter{Category: c.Query("category"), Offset: window.Offset, Limit: window.Limit}
	if raw := c.Query("category_id"); raw != "" {
		id, err := strconv.Atoi(raw)
		if err != nil || id <= 0 {
			apierror.Write(c, http.StatusBadRequest, apierror.CodeValidation, "category_id must be a positive integer")
			return
		}
		filter.CategoryID = id
	}

	out := make([]bookResponse, 0)
	if window.Empty {
		c.JSON(http.StatusOK, out)
		return
	}
	books, err := h.books.List(c.Request.Context(), filter)
	if err != nil {
		writeRepoError(c, err, bookMessages)
		return
	}
	for _, book := range books {
		out = append(out, newBookResponse(book))
	}
	c.JSON(http.StatusOK, out)
}

// Update handles PUT /api/v1/books/{id}: a full replacement, authors included.
func (h *BookHandler) Update(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		invalidIDError(c)
		return
	}
	book, ok := h.bind(c)
	if !ok {
		return
	}
	updated, err := h.books.Update(c.Request.Context(), id, book)
	if err != nil {
		writeRepoError(c, err, bookMessages)
		return
	}
	c.JSON(http.StatusOK, newBookResponse(updated))
}

// Delete handles DELETE /api/v1/books/{id}. Copies and author links are removed by
// ON DELETE CASCADE.
func (h *BookHandler) Delete(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		invalidIDError(c)
		return
	}
	if err := h.books.Delete(c.Request.Context(), id); err != nil {
		writeRepoError(c, err, bookMessages)
		return
	}
	c.Status(http.StatusNoContent)
}
