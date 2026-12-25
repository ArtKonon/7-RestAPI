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

// bookRequest names the category and the authors by id. A missing or null field stays
// empty; the store says which ones a book needs.
type bookRequest struct {
	Title         string   `json:"title"`
	ISBN          string   `json:"isbn"`
	CategoryID    int      `json:"category_id"`
	AuthorIDs     []int    `json:"author_ids"`
	PublishedYear *int     `json:"published_year"`
	Description   *string  `json:"description"`
	Status        string   `json:"status"`
	Price         *float64 `json:"price"`
}

func (r bookRequest) toBook() model.Book {
	authors := make([]model.Author, 0, len(r.AuthorIDs))
	for _, id := range r.AuthorIDs {
		authors = append(authors, model.Author{ID: id})
	}
	return model.Book{
		Title:         r.Title,
		ISBN:          r.ISBN,
		CategoryID:    r.CategoryID,
		Authors:       authors,
		PublishedYear: r.PublishedYear,
		Description:   r.Description,
		Status:        r.Status,
		Price:         r.Price,
	}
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

// CreateBook handles POST /api/v1/books.
func (a *API) CreateBook(c *gin.Context) {
	var req bookRequest
	if !decode(c, &req) {
		return
	}
	book, err := a.Store.CreateBook(c.Request.Context(), req.toBook())
	answer(c, http.StatusCreated, newBookResponse(book), err)
}

// GetBook handles GET /api/v1/books/{id}.
func (a *API) GetBook(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	book, err := a.Store.Book(c.Request.Context(), id)
	answer(c, http.StatusOK, newBookResponse(book), err)
}

// ListBooks handles GET /api/v1/books?page=&limit=&category_id=.
func (a *API) ListBooks(c *gin.Context) {
	offset, limit, ok := pagination(c)
	if !ok {
		return
	}
	filter := repository.BookFilter{Offset: offset, Limit: limit}
	if raw := c.Query("category_id"); raw != "" {
		id, err := strconv.Atoi(raw)
		if err != nil || id < 1 {
			apierror.Write(c, http.StatusBadRequest, apierror.CodeValidation, "category_id must be a positive integer")
			return
		}
		filter.CategoryID = id
	}

	books, err := a.Store.Books(c.Request.Context(), filter)
	out := make([]bookResponse, 0, len(books))
	for _, book := range books {
		out = append(out, newBookResponse(book))
	}
	answer(c, http.StatusOK, out, err)
}

// UpdateBook handles PUT /api/v1/books/{id}: a full replacement, authors included.
func (a *API) UpdateBook(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req bookRequest
	if !decode(c, &req) {
		return
	}
	book, err := a.Store.UpdateBook(c.Request.Context(), id, req.toBook())
	answer(c, http.StatusOK, newBookResponse(book), err)
}

// DeleteBook handles DELETE /api/v1/books/{id}. The database deletes the copies, their
// finished loans and the links to the authors too (ON DELETE CASCADE). A copy that is still
// on loan stops it (409).
func (a *API) DeleteBook(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := a.Store.DeleteBook(c.Request.Context(), id); err != nil {
		apierror.Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
