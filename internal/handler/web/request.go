package web

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

// maxFormBytes is the largest form the pages accept; the JSON API has the same limit.
// net/http itself reads up to 10 MB of a form into memory.
const maxFormBytes = 1 << 20

// SameOrigin is middleware that rejects a change that a browser sends from another site
// (CSRF). It uses the Sec-Fetch-Site and Origin headers, so the forms need no token. Safe
// methods (GET, HEAD, OPTIONS) always pass.
func SameOrigin(c *gin.Context) {
	if http.NewCrossOriginProtection().Check(c.Request) != nil {
		c.Abort()
		c.String(http.StatusForbidden, "cross-origin request rejected")
	}
}

// ReadForm is middleware that reads the form that a page sends, so the handlers can use
// c.PostForm. It stops a request with a form that is too large or damaged.
func ReadForm(c *gin.Context) {
	if c.Request.Method != http.MethodPost {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxFormBytes)
	err := c.Request.ParseForm()
	if err == nil {
		return
	}
	c.Abort()
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		c.String(http.StatusRequestEntityTooLarge, "The form is too large. Shorten the text and send it again.")
		return
	}
	c.String(http.StatusBadRequest, "invalid form data")
}

// pathID returns the id in the address of the page, or 0 when there is no number. No
// record has the id 0, so the store answers "not found".
func pathID(c *gin.Context) int {
	id, _ := strconv.Atoi(c.Param("id"))
	return id
}
