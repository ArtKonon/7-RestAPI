// Package apierror turns an error into the answer for the client. The API sends it as JSON:
//
//	{"error": {"code": "not_found", "message": "book not found"}}
package apierror

import (
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"libratrack/internal/auth"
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

// Fail aborts the request and sends the answer to err.
func Fail(c *gin.Context, err error) {
	status, code, text := Explain(c, err)
	Write(c, status, code, text)
}

// Explain returns the answer to err. The API and the web pages use it, so the same mistake
// gives the same status and the same text. An error that no client can cause is a failure
// of the server: only the request log gets its text.
func Explain(c *gin.Context, err error) (status int, code, text string) {
	text = err.Error()
	var limit auth.LimitError
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials), errors.Is(err, auth.ErrUnauthorized):
		return http.StatusUnauthorized, CodeUnauthorized, text
	case errors.As(err, &limit):
		c.Header("Retry-After", strconv.Itoa(int(math.Ceil(limit.Wait.Seconds()))))
		return http.StatusTooManyRequests, CodeTooManyRequests, text
	case errors.Is(err, repository.ErrNotFound):
		return http.StatusNotFound, CodeNotFound, text
	case errors.Is(err, repository.ErrEmailTaken): // one of the conflicts, with its own code
		return http.StatusConflict, CodeDuplicateEmail, text
	case errors.Is(err, repository.ErrConflict):
		return http.StatusConflict, CodeConflict, text
	case errors.Is(err, repository.ErrInvalidReference):
		return http.StatusUnprocessableEntity, CodeInvalidReference, text
	case errors.Is(err, repository.ErrInvalidValue), errors.Is(err, auth.ErrInvalidEmail),
		errors.Is(err, auth.ErrShortPassword), errors.Is(err, auth.ErrLongPassword):
		return http.StatusUnprocessableEntity, CodeValidation, text
	}
	_ = c.Error(err)
	return http.StatusInternalServerError, CodeInternal, "internal server error"
}
