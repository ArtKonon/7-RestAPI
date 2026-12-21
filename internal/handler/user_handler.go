package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"libratrack/internal/model"
	"libratrack/internal/repository"
)

// UserHandler serves the admin routes under /api/v1/users.
type UserHandler struct {
	users repository.UserRepository
}

// NewUserHandler returns a handler backed by users.
func NewUserHandler(users repository.UserRepository) *UserHandler {
	return &UserHandler{users: users}
}

// List handles GET /api/v1/users.
func (h *UserHandler) List(c *gin.Context) {
	users, err := h.users.List(c.Request.Context())
	if err != nil {
		writeRepoError(c, err, errorMessages{})
		return
	}
	out := make([]userResponse, 0, len(users))
	for _, user := range users {
		out = append(out, newUserResponse(user))
	}
	c.JSON(http.StatusOK, out)
}

// UpdateRole handles PUT /api/v1/users/{id}/role. The id is parsed as a number before
// it reaches the database (GORM treats a non-numeric string as raw SQL). The last admin
// keeps the role (409): without an admin nobody could manage roles.
func (h *UserHandler) UpdateRole(c *gin.Context) {
	id, ok := parseID(c.Param("id"))
	if !ok {
		invalidIDError(c)
		return
	}
	var req struct {
		Role *string `json:"role"`
	}
	if err := decodeJSON(c, &req); err != nil {
		validationError(c, "invalid request body")
		return
	}
	role, _ := requiredString(req.Role)
	role = strings.ToLower(role)
	if !model.IsValidRole(role) {
		validationError(c, "role must be one of reader, librarian, admin")
		return
	}

	user, err := h.users.UpdateRole(c.Request.Context(), id, role)
	if err != nil {
		writeRepoError(c, err, errorMessages{
			NotFound: "user not found",
			Conflict: "this is the last administrator, make another account admin first",
		})
		return
	}
	c.JSON(http.StatusOK, newUserResponse(user))
}
