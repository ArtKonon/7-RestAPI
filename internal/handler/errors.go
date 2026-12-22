// Package handler holds the JSON API handlers. Handlers parse and validate HTTP input,
// call a repository and map its errors to the shared error envelope (see apierror).
package handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"libratrack/internal/apierror"
	"libratrack/internal/repository"
)

// errorMessages are the client-facing messages for repository errors. Empty fields
// fall back to generic messages.
type errorMessages struct {
	NotFound         string
	Conflict         string
	InvalidReference string
}

// writeRepoError sends the response that matches a repository error. Unknown errors
// become a 500 without internal details; the error itself goes to the request log.
func writeRepoError(c *gin.Context, err error, msg errorMessages) {
	switch {
	case errors.Is(err, repository.ErrNotFound):
		apierror.Write(c, http.StatusNotFound, apierror.CodeNotFound, fallback(msg.NotFound, "resource not found"))
	case errors.Is(err, repository.ErrConflict):
		apierror.Write(c, http.StatusConflict, apierror.CodeConflict, fallback(msg.Conflict, "the request conflicts with existing data"))
	case errors.Is(err, repository.ErrInvalidReference):
		apierror.Write(c, http.StatusUnprocessableEntity, apierror.CodeInvalidReference, fallback(msg.InvalidReference, "a referenced record does not exist"))
	case errors.Is(err, repository.ErrInvalidValue):
		validationError(c, "a value is too long, out of range or has characters that cannot be stored")
	default:
		apierror.Internal(c, err)
	}
}

func validationError(c *gin.Context, message string) {
	apierror.Write(c, http.StatusUnprocessableEntity, apierror.CodeValidation, message)
}

func invalidIDError(c *gin.Context) {
	apierror.Write(c, http.StatusBadRequest, apierror.CodeInvalidID, "id must be an integer from 0 to 4294967295")
}

func invalidPaginationError(c *gin.Context) {
	apierror.Write(c, http.StatusBadRequest, apierror.CodeInvalidPagination, "page and limit must be integers >= 1")
}

func fallback(value, def string) string {
	if value == "" {
		return def
	}
	return value
}
