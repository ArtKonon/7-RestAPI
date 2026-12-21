package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"libratrack/internal/model"
	"libratrack/internal/repository"
	"libratrack/internal/validate"
)

// CategoryHandler serves /api/v1/categories.
type CategoryHandler struct {
	categories repository.CategoryRepository
}

// NewCategoryHandler returns a handler backed by categories.
func NewCategoryHandler(categories repository.CategoryRepository) *CategoryHandler {
	return &CategoryHandler{categories: categories}
}

var categoryMessages = errorMessages{
	NotFound: "category not found",
	Conflict: "category already exists",
}

// Create handles POST /api/v1/categories. Names are unique ignoring case (409).
func (h *CategoryHandler) Create(c *gin.Context) {
	var req struct {
		Name *string `json:"name"`
	}
	if err := decodeJSON(c, &req); err != nil {
		validationError(c, "invalid request body")
		return
	}
	name, err := requiredText("name", req.Name, validate.MaxNameLength)
	if err != nil {
		validationError(c, err.Error())
		return
	}
	category := model.Category{Name: name}
	if err := h.categories.Create(c.Request.Context(), &category); err != nil {
		writeRepoError(c, err, categoryMessages)
		return
	}
	c.JSON(http.StatusCreated, category)
}

// List handles GET /api/v1/categories.
func (h *CategoryHandler) List(c *gin.Context) {
	categories, err := h.categories.List(c.Request.Context())
	if err != nil {
		writeRepoError(c, err, categoryMessages)
		return
	}
	c.JSON(http.StatusOK, categories)
}

// Get handles GET /api/v1/categories/{id}.
func (h *CategoryHandler) Get(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		invalidIDError(c)
		return
	}
	category, err := h.categories.GetByID(c.Request.Context(), id)
	if err != nil {
		writeRepoError(c, err, categoryMessages)
		return
	}
	c.JSON(http.StatusOK, category)
}
