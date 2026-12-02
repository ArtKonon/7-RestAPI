package middleware

import (
	"net/http"
	"slices"

	"github.com/gin-gonic/gin"

	"libratrack/internal/apierror"
)

// RequireRole lets the request through only when the role stored by AuthMiddleware is
// one of allowed: 401 without a role, 403 with a role that is not allowed.
// It must run after AuthMiddleware.
func RequireRole(allowed ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		role := c.GetString(ContextRole)
		if role == "" {
			apierror.Write(c, http.StatusUnauthorized, apierror.CodeUnauthorized, "unauthorized")
			return
		}
		if !slices.Contains(allowed, role) {
			apierror.Write(c, http.StatusForbidden, apierror.CodeForbidden, "forbidden")
			return
		}
		c.Next()
	}
}
