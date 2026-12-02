// Package web renders the HTML catalog with templ and htmx. The handlers work with any
// repository.BookRepository, so the same pages run on the in-memory store and on
// PostgreSQL.
package web

import (
	"bytes"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/a-h/templ"

	"libratrack/internal/repository"
	pages "libratrack/web/templates/pages"
)

// devCookieSecret signs profile cookies when no secret is configured. It is meant for
// local development only: set COOKIE_SECRET for any shared deployment.
const devCookieSecret = "libratrack-local-demo-secret"

// Handler serves the HTML pages.
type Handler struct {
	repo         repository.BookRepository
	cookieSecret []byte
}

// Option configures a Handler.
type Option func(*Handler)

// WithCookieSecret sets the HMAC key of the profile cookie. An empty secret keeps the
// development default.
func WithCookieSecret(secret string) Option {
	return func(h *Handler) {
		if secret = strings.TrimSpace(secret); secret != "" {
			h.cookieSecret = []byte(secret)
		}
	}
}

// NewHandler returns a Handler that reads and writes books through repo.
func NewHandler(repo repository.BookRepository, opts ...Option) *Handler {
	h := &Handler{repo: repo, cookieSecret: []byte(devCookieSecret)}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// StartPage handles GET /.
func (h *Handler) StartPage(w http.ResponseWriter, r *http.Request) {
	h.renderPage(w, r, pages.StartPage(), pages.StartContent(), http.StatusOK)
}

// Clock handles GET /clock; htmx polls it every 2 seconds from the start page.
func (h *Handler) Clock(w http.ResponseWriter, r *http.Request) {
	if isHTMX(r) {
		h.renderComponent(w, r, pages.ClockBox(time.Now().Format(time.RFC1123)), http.StatusOK)
		return
	}
	h.renderPage(w, r, pages.StartPage(), pages.StartContent(), http.StatusOK)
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
func (h *Handler) renderComponent(w http.ResponseWriter, r *http.Request, component templ.Component, status int) {
	var buf bytes.Buffer
	if err := component.Render(r.Context(), &buf); err != nil {
		serverError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

func serverError(w http.ResponseWriter, err error) {
	log.Printf("web: %v", err)
	http.Error(w, "internal server error", http.StatusInternalServerError)
}
