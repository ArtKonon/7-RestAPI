package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"libratrack/internal/model"
)

// CreateCopy handles POST /api/v1/books/{id}/copies. The status is "available" when the body
// has none. An unknown book gives 404, because its id is in the path.
func (a *API) CreateCopy(c *gin.Context) {
	bookID, ok := pathID(c)
	if !ok {
		return
	}
	var req struct {
		InventoryNo string `json:"inventory_no"`
		Status      string `json:"status"`
	}
	if !decode(c, &req) {
		return
	}
	item := model.Copy{BookID: bookID, InventoryNo: req.InventoryNo, Status: req.Status}
	item, err := a.Store.CreateCopy(c.Request.Context(), item)
	answer(c, http.StatusCreated, item, err)
}

// ListCopies handles GET /api/v1/books/{id}/copies.
func (a *API) ListCopies(c *gin.Context) {
	bookID, ok := pathID(c)
	if !ok {
		return
	}
	copies, err := a.Store.Copies(c.Request.Context(), bookID)
	answer(c, http.StatusOK, copies, err)
}

// GetAvailability handles GET /api/v1/books/{id}/availability. Copies on loan are not
// available.
func (a *API) GetAvailability(c *gin.Context) {
	bookID, ok := pathID(c)
	if !ok {
		return
	}
	availability, err := a.Store.Availability(c.Request.Context(), bookID)
	answer(c, http.StatusOK, availability, err)
}
