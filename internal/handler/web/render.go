// Package web renders the HTML catalog with templ and htmx.
package web

import (
	"bytes"
	"net/http"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/gin-gonic/gin"

	"libratrack/internal/apierror"
	"libratrack/internal/auth"
	"libratrack/internal/repository"
	"libratrack/web/templates"
)

// Handler serves the HTML pages. app.NewRouterWithDB fills every field.
type Handler struct {
	Store *repository.Store
	Auth  *auth.Service
}

// StartPage handles GET /.
func (h *Handler) StartPage(c *gin.Context) {
	render(c, http.StatusOK, templates.StartPage(clock(), viewer(c)))
}

// Clock handles GET /clock. An open start page asks for the time every 2 seconds.
func (h *Handler) Clock(c *gin.Context) {
	c.String(http.StatusOK, clock())
}

func clock() string {
	return time.Now().Format(time.RFC1123)
}

// render sends a page. It renders into a buffer first, so an error in a template becomes
// a clean 500 and not half of a page.
func render(c *gin.Context, status int, page templ.Component) {
	var html bytes.Buffer
	if err := page.Render(c.Request.Context(), &html); err != nil {
		sendError(c, err)
		return
	}
	c.Data(status, "text/html; charset=utf-8", html.Bytes())
}

// explain returns what a page says about err, and the status of the page. The text for a
// mistake of the user, such as "title is required", becomes a sentence. Without an error
// the page says nothing.
func explain(c *gin.Context, err error) (problem string, status int) {
	if err == nil {
		return "", http.StatusOK
	}
	status, _, problem = apierror.Explain(c, err)
	if status == http.StatusInternalServerError {
		return "The server could not complete the request. Try again.", status
	}
	return strings.ToUpper(problem[:1]) + problem[1:] + ".", status
}

// sendError answers with a plain text that explains err. When the server refuses to delete
// a book, forms.js shows this text.
func sendError(c *gin.Context, err error) {
	problem, status := explain(c, err)
	c.String(status, problem)
}
