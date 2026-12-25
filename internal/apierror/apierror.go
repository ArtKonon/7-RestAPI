// Package apierror writes the JSON error envelope shared by handlers and middleware:
//
//	{"error": {"code": "not_found", "message": "Book not found"}}
package apierror

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"libratrack/internal/repository"
)

// Error codes used in responses.
const (
	CodeInvalidID         = "invalid_id"
	CodeInvalidPagination = "invalid_pagination"
	CodeValidation        = "validation_error"
	CodeNotFound          = "not_found"
	CodeMethodNotAllowed  = "method_not_allowed"
	CodeConflict          = "conflict"
	CodeInvalidReference  = "invalid_reference"
	CodeDuplicateEmail    = "duplicate_email"
	CodeUnauthorized      = "unauthorized"
	CodeForbidden         = "forbidden"
	CodeTooManyRequests   = "too_many_requests"
	CodeInternal          = "internal_server_error"
)

// Body is the top-level error response.
type Body struct {
	Error Detail `json:"error"`
}

// Detail holds a machine-readable code and a human-readable message.
type Detail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Write aborts the request and sends the error envelope with the given status.
func Write(c *gin.Context, status int, code, message string) {
	c.AbortWithStatusJSON(status, Body{Error: Detail{Code: code, Message: message}})
}

// Status returns the status and the code of the answer to an error of the store. An error
// that no client can cause gives 500; its text is not for the client.
func Status(err error) (status int, code string) {
	switch {
	case errors.Is(err, repository.ErrNotFound):
		return http.StatusNotFound, CodeNotFound
	case errors.Is(err, repository.ErrConflict):
		return http.StatusConflict, CodeConflict
	case errors.Is(err, repository.ErrInvalidReference):
		return http.StatusUnprocessableEntity, CodeInvalidReference
	case errors.Is(err, repository.ErrInvalidValue):
		return http.StatusUnprocessableEntity, CodeValidation
	}
	return http.StatusInternalServerError, CodeInternal
}

// Internal records err for the request log and sends a generic 500 without internal details.
func Internal(c *gin.Context, err error) {
	if err != nil {
		_ = c.Error(err)
	}
	Write(c, http.StatusInternalServerError, CodeInternal, "internal server error")
}
