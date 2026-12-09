// Package apierror writes the JSON error envelope shared by handlers and middleware:
//
//	{"error": {"code": "not_found", "message": "Book not found"}}
package apierror

import (
	"net/http"

	"github.com/gin-gonic/gin"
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

// Internal records err for the request log and sends a generic 500 without internal details.
func Internal(c *gin.Context, err error) {
	if err != nil {
		_ = c.Error(err)
	}
	Write(c, http.StatusInternalServerError, CodeInternal, "internal server error")
}
