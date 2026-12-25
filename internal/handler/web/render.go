// Package web renders the HTML catalog with templ and htmx.
package web

import (
	"bytes"
	"log"
	"net/http"
	"time"

	"github.com/a-h/templ"

	"libratrack/internal/ratelimit"
	"libratrack/internal/repository"
	pages "libratrack/web/templates/pages"
)

// Handler serves the HTML pages. app.NewRouterWithDB fills every field.
type Handler struct {
	Books   repository.BookRepository
	Authors repository.AuthorRepository
	Users   repository.UserRepository
	// EditorsOnly lets only librarians and admins change the catalog. Without it every
	// visitor may change it.
	EditorsOnly bool
	// Logins and Registrations are the limiters of the JSON API, so both entry points
	// count the same attempts.
	Logins        *ratelimit.LoginLimiter
	Registrations *ratelimit.RegistrationLimiter
}

// StartPage handles GET /.
func (h *Handler) StartPage(w http.ResponseWriter, r *http.Request) {
	viewer := h.viewer(r)
	h.renderPage(w, r, pages.StartPage(viewer), pages.StartContent(viewer), http.StatusOK)
}

// Clock handles GET /clock; htmx polls it every 2 seconds from the start page.
func (h *Handler) Clock(w http.ResponseWriter, r *http.Request) {
	if isHTMX(r) {
		h.renderComponent(w, r, pages.ClockBox(time.Now().Format(time.RFC1123)), http.StatusOK)
		return
	}
	h.StartPage(w, r)
}

func isHTMX(r *http.Request) bool {
	return r.Header.Get("HX-Request") == "true"
}

// renderPage sends only the partial for htmx requests and the full page otherwise.
func (h *Handler) renderPage(w http.ResponseWriter, r *http.Request, full, partial templ.Component, status int) {
	if isHTMX(r) && partial != nil {
		h.renderComponent(w, r, partial, status)
		return
	}
	if full == nil {
		full = partial
	}
	h.renderComponent(w, r, full, status)
}

// renderComponent renders into a buffer first, so a template error can still become a
// clean 500 instead of a half-written page.
//
// One address answers htmx with a partial and a browser with a page. Vary keeps the two
// apart in the browser cache: without it the Back button can show the partial, which has
// no styles and no scripts, as the page.
func (h *Handler) renderComponent(w http.ResponseWriter, r *http.Request, component templ.Component, status int) {
	var buf bytes.Buffer
	if err := component.Render(r.Context(), &buf); err != nil {
		serverError(w, err)
		return
	}
	w.Header().Add("Vary", "HX-Request")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

func serverError(w http.ResponseWriter, err error) {
	log.Printf("web: %v", err)
	http.Error(w, "internal server error", http.StatusInternalServerError)
}
