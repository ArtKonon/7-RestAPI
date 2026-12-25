// Package handler holds the JSON API handlers. A handler reads the request, calls the store
// and writes the answer. The rules of a record are not here: package model and the database
// check them, so the API and the web pages follow the same ones.
package handler

import (
	"cmp"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"libratrack/internal/apierror"
	"libratrack/internal/ratelimit"
	"libratrack/internal/repository"
)

const (
	maxBodyBytes = 1 << 20
	maxLimit     = 100
)

// API serves /api/v1 of the server: one method for each route. Package app has the routes
// and the roles that may use them.
type API struct {
	Store         *repository.Store
	Logins        *ratelimit.LoginLimiter
	Registrations *ratelimit.RegistrationLimiter
}

// pathID, decode and pagination each read one part of the request. When it is wrong, they
// write the error and return false, and the handler only has to return.

// pathID reads {id}: an integer from 0 to 4294967295. An id in this range is valid, also
// when no record has it: that is a 404, not a 400.
func pathID(c *gin.Context) (int, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		apierror.Write(c, http.StatusBadRequest, apierror.CodeInvalidID, "id must be an integer from 0 to 4294967295")
	}
	return int(id), err == nil
}

// decode reads the body into dst.
func decode(c *gin.Context, dst any) bool {
	if err := readJSON(c, dst); err != nil {
		validationError(c, "invalid request body")
		return false
	}
	return true
}

// readJSON reads the body into dst: exactly one JSON value with the right types.
func readJSON(c *gin.Context, dst any) error {
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxBodyBytes))
	if err != nil {
		return err
	}
	return json.Unmarshal(body, dst)
}

// pagination reads ?page (1 by default) and ?limit (10 by default, 100 at most) and returns
// how many rows to skip and to read. A page after the last one is valid and empty.
func pagination(c *gin.Context) (offset, limit int, ok bool) {
	// Atoi returns 0 for a text that is not a number and math.MaxInt for a number that is
	// too large, so the errors need no check of their own.
	page, _ := strconv.Atoi(cmp.Or(c.Query("page"), "1"))
	limit, _ = strconv.Atoi(cmp.Or(c.Query("limit"), "10"))
	if page < 1 || limit < 1 {
		apierror.Write(c, http.StatusBadRequest, apierror.CodeInvalidPagination, "page and limit must be integers >= 1")
		return 0, 0, false
	}
	limit = min(limit, maxLimit)
	page = min(page, math.MaxInt/maxLimit) // the offset must not overflow
	return (page - 1) * limit, limit, true
}
