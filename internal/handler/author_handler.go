package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"libratrack/internal/model"
)

// CreateAuthor handles POST /api/v1/authors.
func (a *API) CreateAuthor(c *gin.Context) {
	var req struct {
		FullName string  `json:"full_name"`
		Bio      *string `json:"bio"`
	}
	if !decode(c, &req) {
		return
	}
	author, err := a.Store.CreateAuthor(c.Request.Context(), model.Author{FullName: req.FullName, Bio: req.Bio})
	answer(c, http.StatusCreated, author, err)
}

// ListAuthors handles GET /api/v1/authors.
func (a *API) ListAuthors(c *gin.Context) {
	authors, err := a.Store.Authors(c.Request.Context())
	answer(c, http.StatusOK, authors, err)
}

// GetAuthor handles GET /api/v1/authors/{id}.
func (a *API) GetAuthor(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	author, err := a.Store.Author(c.Request.Context(), id)
	answer(c, http.StatusOK, author, err)
}
