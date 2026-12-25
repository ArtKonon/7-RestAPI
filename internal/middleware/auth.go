package middleware

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"libratrack/internal/apierror"
	"libratrack/internal/auth"
	"libratrack/internal/repository"
)

// Keys under which AuthMiddleware stores the account in the gin context.
const (
	ContextUserID = "user_id"
	ContextRole   = "role"
)

// AuthMiddleware requires "Authorization: Bearer <token>" with a valid, unexpired
// token of an existing account and stores the user id and role in the context. The
// role is read from the store on every request, not from the token, so a role change or
// a removed account takes effect at once.
func AuthMiddleware(store *repository.Store) gin.HandlerFunc {
	unauthorized := func(c *gin.Context) {
		apierror.Write(c, http.StatusUnauthorized, apierror.CodeUnauthorized, "unauthorized")
	}
	return func(c *gin.Context) {
		scheme, token, found := strings.Cut(strings.TrimSpace(c.GetHeader("Authorization")), " ")
		token = strings.TrimSpace(token)
		if !found || !strings.EqualFold(scheme, "Bearer") || token == "" {
			unauthorized(c)
			return
		}

		claims, err := auth.ParseToken(token)
		if err != nil {
			unauthorized(c)
			return
		}
		user, err := store.User(c.Request.Context(), claims.UserID)
		if errors.Is(err, repository.ErrNotFound) {
			unauthorized(c)
			return
		}
		if err != nil {
			apierror.Internal(c, err)
			return
		}

		c.Set(ContextUserID, user.ID)
		c.Set(ContextRole, user.Role)
		c.Next()
	}
}
