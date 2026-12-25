package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"libratrack/internal/model"
)

// CreateCategory handles POST /api/v1/categories. Names are unique ignoring case (409).
func (a *API) CreateCategory(c *gin.Context) {
	var req struct {
		Name string `json:"name"`
	}
	if !decode(c, &req) {
		return
	}
	category, err := a.Store.CreateCategory(c.Request.Context(), model.Category{Name: req.Name})
	answer(c, http.StatusCreated, category, err)
}

// ListCategories handles GET /api/v1/categories.
func (a *API) ListCategories(c *gin.Context) {
	categories, err := a.Store.Categories(c.Request.Context())
	answer(c, http.StatusOK, categories, err)
}

// GetCategory handles GET /api/v1/categories/{id}.
func (a *API) GetCategory(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	category, err := a.Store.Category(c.Request.Context(), id)
	answer(c, http.StatusOK, category, err)
}
