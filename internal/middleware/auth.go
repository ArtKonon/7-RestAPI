package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"libratrack/internal/apierror"
	"libratrack/internal/auth"
)

// Keys under which AuthMiddleware stores the token claims in the gin context.
const (
	ContextUserID = "user_id"
	ContextRole   = "role"
)

// AuthMiddleware requires "Authorization: Bearer <token>" with a valid, unexpired
// token and stores the user id and role in the context.
func AuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		scheme, token, found := strings.Cut(strings.TrimSpace(c.GetHeader("Authorization")), " ")
		token = strings.TrimSpace(token)
		if !found || !strings.EqualFold(scheme, "Bearer") || token == "" {
			apierror.Write(c, http.StatusUnauthorized, apierror.CodeUnauthorized, "unauthorized")
			return
		}

		claims, err := auth.ParseToken(token)
		if err != nil {
			apierror.Write(c, http.StatusUnauthorized, apierror.CodeUnauthorized, "unauthorized")
			return
		}

		c.Set(ContextUserID, claims.UserID)
		c.Set(ContextRole, claims.Role)
		c.Next()
	}
}
