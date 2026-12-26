package middleware

import (
	"net/http"
	"slices"

	"github.com/gin-gonic/gin"

	"libratrack/internal/apierror"
)

// RequireRole lets the request through only when the role stored by AuthMiddleware is one of
// allowed. It must run after AuthMiddleware: a request without a role is refused too.
func RequireRole(allowed ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !slices.Contains(allowed, c.GetString(ContextRole)) {
			apierror.Write(c, http.StatusForbidden, apierror.CodeForbidden, "forbidden")
		}
	}
}
