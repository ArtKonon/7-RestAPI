package web

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"

	"libratrack/internal/auth"
	pages "libratrack/web/templates/pages"
)

// RegisterPage handles GET /register?next=.
func (h *Handler) RegisterPage(w http.ResponseWriter, r *http.Request) {
	h.renderRegister(w, r, pages.RegisterForm{Next: safeNext(r.URL.Query().Get("next"))}, http.StatusOK)
}

// Register handles POST /register. The new account is a reader and is signed in at
// once; an invalid form is shown again with the error and without the passwords.
// Too many registrations from one client get 429 with Retry-After.
func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	if h.accounts == nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form data", http.StatusBadRequest)
		return
	}
	form := pages.RegisterForm{
		Email: strings.TrimSpace(r.FormValue("email")),
		Next:  safeNext(r.FormValue("next")),
	}
	ip := clientIP(r)
	if h.registrations != nil {
		if ok, wait := h.registrations.Allow(ip); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
			form.Error = "Too many registration attempts from your network. Try again in " +
				strconv.Itoa(int(math.Ceil(wait.Minutes()))) + " min."
			h.renderRegister(w, r, form, http.StatusTooManyRequests)
			return
		}
	}
	password := r.FormValue("password")
	if password != r.FormValue("password_confirm") {
		form.Error = "The passwords do not match."
		h.renderRegister(w, r, form, http.StatusUnprocessableEntity)
		return
	}

	user, err := auth.Register(r.Context(), h.accounts, form.Email, password)
	if h.registrations != nil && !auth.IsInputError(err) {
		h.registrations.Attempted(ip)
	}
	if message, status := registrationError(err, password); message != "" {
		form.Error = message
		h.renderRegister(w, r, form, status)
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	h.startSession(w, r, user, form.Next)
}

// registrationError turns an input error of auth.Register into a message for the form
// and its status. Other errors give an empty message.
func registrationError(err error, password string) (string, int) {
	switch {
	case errors.Is(err, auth.ErrInvalidEmail):
		return "Enter a valid email address, for example name@example.com.", http.StatusUnprocessableEntity
	case errors.Is(err, auth.ErrInvalidPassword) && len(password) < auth.MinPasswordLength:
		return "Use a password of at least 8 characters.", http.StatusUnprocessableEntity
	case errors.Is(err, auth.ErrInvalidPassword):
		// The limit is in bytes (bcrypt): a letter outside ASCII takes 2 to 4 of them.
		return "This password is too long. Use at most 72 bytes; a letter outside the English alphabet takes 2 to 4.", http.StatusUnprocessableEntity
	case errors.Is(err, auth.ErrEmailTaken):
		return "An account with this email already exists. Sign in instead.", http.StatusConflict
	}
	return "", 0
}

func (h *Handler) renderRegister(w http.ResponseWriter, r *http.Request, form pages.RegisterForm, status int) {
	viewer := h.viewer(r)
	h.renderPage(w, r, pages.RegisterPage(form, viewer), pages.RegisterContent(form, viewer), status)
}
