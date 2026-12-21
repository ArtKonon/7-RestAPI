// Package web renders the HTML catalog with templ and htmx. The handlers work with any
// repository.BookRepository, so the same pages run on the in-memory store and on
// PostgreSQL.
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

// Handler serves the HTML pages.
type Handler struct {
	repo repository.BookRepository
	// accounts enables sign-in; nil means the catalog has no user accounts.
	accounts Accounts
	// editorsOnly lets only librarians and admins change the catalog.
	editorsOnly bool
	// limiter throttles failed sign-ins; nil turns throttling off.
	limiter *ratelimit.LoginLimiter
	// registrations limits new accounts per client; nil turns the limit off.
	registrations *ratelimit.RegistrationLimiter
}

// Option configures a Handler.
type Option func(*Handler)

// WithAccounts enables sign-in against accounts.
func WithAccounts(accounts Accounts) Option {
	return func(h *Handler) { h.accounts = accounts }
}

// WithEditorsOnly lets only signed-in librarians and admins change the catalog.
// Without it every visitor may change it.
func WithEditorsOnly(enabled bool) Option {
	return func(h *Handler) { h.editorsOnly = enabled }
}

// WithLoginLimiter throttles failed sign-ins. Share one limiter with the API login, so
// both entry points count the same failures.
func WithLoginLimiter(limiter *ratelimit.LoginLimiter) Option {
	return func(h *Handler) { h.limiter = limiter }
}

// WithRegistrationLimiter limits registrations per client. Share one limiter with the
// API registration, so both entry points count the same attempts.
func WithRegistrationLimiter(limiter *ratelimit.RegistrationLimiter) Option {
	return func(h *Handler) { h.registrations = limiter }
}

// NewHandler returns a Handler that reads and writes books through repo.
func NewHandler(repo repository.BookRepository, opts ...Option) *Handler {
	h := &Handler{repo: repo}
	for _, opt := range opts {
		opt(h)
	}
	return h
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
