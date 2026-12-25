package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"libratrack/internal/apierror"
)

// answer writes value as JSON, or the error when there is one.
func answer(c *gin.Context, status int, value any, err error) {
	if err != nil {
		apierror.Fail(c, err)
		return
	}
	c.JSON(status, value)
}

func validationError(c *gin.Context, message string) {
	apierror.Write(c, http.StatusUnprocessableEntity, apierror.CodeValidation, message)
}
