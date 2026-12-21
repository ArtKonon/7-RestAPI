package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"libratrack/internal/model"
	"libratrack/internal/repository"
	"libratrack/internal/validate"
)

// AuthorHandler serves /api/v1/authors.
type AuthorHandler struct {
	authors repository.AuthorRepository
}

// NewAuthorHandler returns a handler backed by authors.
func NewAuthorHandler(authors repository.AuthorRepository) *AuthorHandler {
	return &AuthorHandler{authors: authors}
}

var authorMessages = errorMessages{NotFound: "author not found"}

// Create handles POST /api/v1/authors.
func (h *AuthorHandler) Create(c *gin.Context) {
	var req struct {
		FullName *string `json:"full_name"`
		Bio      *string `json:"bio"`
	}
	if err := decodeJSON(c, &req); err != nil {
		validationError(c, "invalid request body")
		return
	}
	name, err := requiredText("full_name", req.FullName, validate.MaxNameLength)
	if err != nil {
		validationError(c, err.Error())
		return
	}
	if err := checkOptionalText("bio", req.Bio); err != nil {
		validationError(c, err.Error())
		return
	}
	author := model.Author{FullName: name, Bio: req.Bio}
	if err := h.authors.Create(c.Request.Context(), &author); err != nil {
		writeRepoError(c, err, authorMessages)
		return
	}
	c.JSON(http.StatusCreated, author)
}

// List handles GET /api/v1/authors.
func (h *AuthorHandler) List(c *gin.Context) {
	authors, err := h.authors.List(c.Request.Context())
	if err != nil {
		writeRepoError(c, err, authorMessages)
		return
	}
	c.JSON(http.StatusOK, authors)
}

// Get handles GET /api/v1/authors/{id}.
func (h *AuthorHandler) Get(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		invalidIDError(c)
		return
	}
	author, err := h.authors.GetByID(c.Request.Context(), id)
	if err != nil {
		writeRepoError(c, err, authorMessages)
		return
	}
	c.JSON(http.StatusOK, author)
}
