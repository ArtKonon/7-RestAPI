package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"libratrack/internal/apierror"
)

// answer writes value as JSON, or the error when there is one.
func answer(c *gin.Context, status int, value any, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(status, value)
}

// fail writes an error of the store: its kind gives the status, and its text is made for
// the client. Any other error is a failure of the server: only the request log gets it, and
// the client gets a general 500.
func fail(c *gin.Context, err error) {
	status, code := apierror.Status(err)
	if status == http.StatusInternalServerError {
		apierror.Internal(c, err)
		return
	}
	apierror.Write(c, status, code, err.Error())
}

func validationError(c *gin.Context, message string) {
	apierror.Write(c, http.StatusUnprocessableEntity, apierror.CodeValidation, message)
}
