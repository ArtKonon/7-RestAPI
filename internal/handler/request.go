package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"libratrack/internal/validate"
)

const (
	maxBodyBytes = 1 << 20
	defaultPage  = 1
	defaultLimit = 10
	maxLimit     = 100
)

var errTrailingData = errors.New("unexpected data after the JSON value")

// decodeJSON decodes exactly one JSON value from the request body into dst. An empty
// body, broken JSON, a value of the wrong type and data after the value are errors.
func decodeJSON(c *gin.Context, dst any) error {
	if c.Request.Body == nil {
		return io.EOF
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, maxBodyBytes))
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return errTrailingData
	}
	return nil
}

// parseID parses an {id} path parameter: an integer from 0 to 4294967295. A valid id
// that does not exist is a 404, not a 400.
func parseID(raw string) (int, bool) {
	id, err := strconv.ParseUint(raw, 10, 32)
	return int(id), err == nil
}

// pageWindow is a validated ?page=&limit= pair.
type pageWindow struct {
	Offset int
	Limit  int
	// Empty is true when the page starts beyond any possible data, for example
	// page=9223372036854775807: the offset would overflow int.
	Empty bool
}

// parsePagination reads ?page (default 1) and ?limit (default 10). Both must be
// integers >= 1, and limit is capped at 100. It returns false for invalid values.
func parsePagination(c *gin.Context) (pageWindow, bool) {
	page, ok := positiveInt(c.Query("page"), defaultPage)
	if !ok {
		return pageWindow{}, false
	}
	limit, ok := positiveInt(c.Query("limit"), defaultLimit)
	if !ok {
		return pageWindow{}, false
	}
	limit = min(limit, maxLimit)

	if page-1 > math.MaxInt/limit {
		return pageWindow{Limit: limit, Empty: true}, true
	}
	return pageWindow{Offset: (page - 1) * limit, Limit: limit}, true
}

// positiveInt parses an integer >= 1. Positive numbers too large for int are
// returned as math.MaxInt: they are valid, just far beyond the data.
func positiveInt(raw string, def int) (int, bool) {
	if raw == "" {
		return def, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		var numErr *strconv.NumError
		if errors.As(err, &numErr) && errors.Is(numErr.Err, strconv.ErrRange) && !strings.HasPrefix(raw, "-") {
			return math.MaxInt, true
		}
		return 0, false
	}
	return n, n >= 1
}

// requiredString returns the trimmed value and whether it is present and not blank.
func requiredString(value *string) (string, bool) {
	if value == nil {
		return "", false
	}
	trimmed := strings.TrimSpace(*value)
	return trimmed, trimmed != ""
}

// requiredText returns the trimmed value of a required text field. The error names the
// field: the value is missing, blank, too long (in characters) or cannot be stored.
func requiredText(name string, value *string, maxLength int) (string, error) {
	text, ok := requiredString(value)
	if !ok {
		return "", fmt.Errorf("%s is required", name)
	}
	if err := validate.Text(text, maxLength); err != nil {
		return "", fmt.Errorf("%s %w", name, err)
	}
	return text, nil
}

// checkOptionalText returns an error that names the field when value is given and
// cannot be stored. Optional texts have no length limit of their own.
func checkOptionalText(name string, value *string) error {
	if value == nil {
		return nil
	}
	if err := validate.Text(*value, 0); err != nil {
		return fmt.Errorf("%s %w", name, err)
	}
	return nil
}
