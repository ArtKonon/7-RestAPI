package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// ListUsers handles GET /api/v1/users. model.User keeps the password hash out of the JSON.
func (a *API) ListUsers(c *gin.Context) {
	users, err := a.Store.Users(c.Request.Context())
	answer(c, http.StatusOK, users, err)
}

// UpdateRole handles PUT /api/v1/users/{id}/role. The last admin keeps the role (409):
// without an admin nobody could manage roles.
func (a *API) UpdateRole(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req struct {
		Role string `json:"role"`
	}
	if !decode(c, &req) {
		return
	}
	role := strings.ToLower(strings.TrimSpace(req.Role))
	user, err := a.Store.UpdateRole(c.Request.Context(), id, role)
	answer(c, http.StatusOK, user, err)
}
