package handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"libratrack/internal/model"
	"libratrack/internal/repository"
	"libratrack/internal/validate"
)

// CopyHandler serves /api/v1/books/{id}/copies and /api/v1/books/{id}/availability.
type CopyHandler struct {
	copies repository.CopyRepository
}

// NewCopyHandler returns a handler backed by copies.
func NewCopyHandler(copies repository.CopyRepository) *CopyHandler {
	return &CopyHandler{copies: copies}
}

type availabilityResponse struct {
	BookID          int   `json:"book_id"`
	TotalCopies     int64 `json:"total_copies"`
	AvailableCopies int64 `json:"available_copies"`
}

var copyMessages = errorMessages{
	NotFound: "book not found",
	Conflict: "inventory_no already exists",
}

// Create handles POST /api/v1/books/{id}/copies. The status defaults to "available".
func (h *CopyHandler) Create(c *gin.Context) {
	bookID, ok := parseID(c.Param("id"))
	if !ok {
		invalidIDError(c)
		return
	}
	var req struct {
		InventoryNo *string `json:"inventory_no"`
		Status      *string `json:"status"`
	}
	if err := decodeJSON(c, &req); err != nil {
		validationError(c, "invalid request body")
		return
	}
	inventoryNo, err := requiredText("inventory_no", req.InventoryNo, validate.MaxInventoryNoLength)
	if err != nil {
		validationError(c, err.Error())
		return
	}
	status := model.CopyStatusAvailable
	if value, given := requiredString(req.Status); given {
		status = value
	}
	if !model.IsValidCopyStatus(status) {
		validationError(c, "status must be one of available, lost, damaged")
		return
	}

	item := model.Copy{BookID: bookID, InventoryNo: inventoryNo, Status: status}
	err = h.copies.Create(c.Request.Context(), &item)
	if errors.Is(err, repository.ErrInvalidReference) {
		// The only reference of a copy is its book, which comes from the path: 404.
		err = repository.ErrNotFound
	}
	if err != nil {
		writeRepoError(c, err, copyMessages)
		return
	}
	c.JSON(http.StatusCreated, item)
}

// List handles GET /api/v1/books/{id}/copies.
func (h *CopyHandler) List(c *gin.Context) {
	bookID, ok := parseID(c.Param("id"))
	if !ok {
		invalidIDError(c)
		return
	}
	copies, err := h.copies.ListByBook(c.Request.Context(), bookID)
	if err != nil {
		writeRepoError(c, err, copyMessages)
		return
	}
	c.JSON(http.StatusOK, copies)
}

// Availability handles GET /api/v1/books/{id}/availability. Copies on loan are not available.
func (h *CopyHandler) Availability(c *gin.Context) {
	bookID, ok := parseID(c.Param("id"))
	if !ok {
		invalidIDError(c)
		return
	}
	availability, err := h.copies.Availability(c.Request.Context(), bookID)
	if err != nil {
		writeRepoError(c, err, copyMessages)
		return
	}
	c.JSON(http.StatusOK, availabilityResponse{
		BookID:          availability.BookID,
		TotalCopies:     availability.Total,
		AvailableCopies: availability.Available,
	})
}
