package middleware

import (
	"strings"

	"github.com/gin-gonic/gin"

	"libratrack/internal/apierror"
	"libratrack/internal/auth"
)

// Keys under which AuthMiddleware stores the account in the gin context.
const (
	ContextUserID = "user_id"
	ContextEmail  = "email"
	ContextRole   = "role"
)

// AuthMiddleware requires "Authorization: Bearer <token>" with the token of an account and
// stores the id, the email and the role of the account in the context.
func AuthMiddleware(service *auth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		scheme, token, _ := strings.Cut(strings.TrimSpace(c.GetHeader("Authorization")), " ")
		if !strings.EqualFold(scheme, "Bearer") {
			token = ""
		}
		user, err := service.UserByToken(c.Request.Context(), strings.TrimSpace(token))
		if err != nil {
			apierror.Fail(c, err)
			return
		}
		c.Set(ContextUserID, user.ID)
		c.Set(ContextEmail, user.Email)
		c.Set(ContextRole, user.Role)
	}
}
