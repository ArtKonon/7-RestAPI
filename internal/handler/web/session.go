package web

import (
	"context"
	"errors"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"libratrack/internal/auth"
	"libratrack/internal/model"
	"libratrack/internal/repository"
	pages "libratrack/web/templates/pages"
	"libratrack/web/templates/partials"
)

// Accounts is what sign-in and registration need from the user store;
// repository.UserRepository satisfies it.
type Accounts interface {
	GetByEmail(ctx context.Context, email string) (model.User, error)
	GetByID(ctx context.Context, id int) (model.User, error)
	Create(ctx context.Context, user *model.User) error
}

const (
	sessionCookieName = "libratrack_session"
	// sessionTTL is shorter than the API token lifetime: a browser is easier to leave
	// signed in on a shared computer.
	sessionTTL = 12 * time.Hour
	// defaultNext is opened after sign-in and sign-out.
	defaultNext = "/books"
)

type (
	viewerKey   struct{}
	clientIPKey struct{}
)

// WithClientIP stores the client address in ctx. The router sets it, because only the
// router knows which proxies are trusted to report the real address.
func WithClientIP(ctx context.Context, ip string) context.Context {
	return context.WithValue(ctx, clientIPKey{}, ip)
}

// clientIP returns the address stored by WithClientIP, or the peer address.
func clientIP(r *http.Request) string {
	if ip, ok := r.Context().Value(clientIPKey{}).(string); ok && ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// viewer returns who sends the request. The session cookie holds a signed token with
// the user id; the role is read from the database on every request, so a changed or
// removed account takes effect at once.
func (h *Handler) viewer(r *http.Request) partials.Viewer {
	if v, ok := r.Context().Value(viewerKey{}).(partials.Viewer); ok {
		return v
	}
	v := partials.Viewer{SignInEnabled: h.accounts != nil}
	if user, ok := h.sessionUser(r); ok {
		v.Email, v.Role = user.Email, user.Role
	}
	v.CanEdit = !h.editorsOnly || isEditor(v.Role)
	return v
}

func (h *Handler) sessionUser(r *http.Request) (model.User, bool) {
	if h.accounts == nil {
		return model.User{}, false
	}
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return model.User{}, false
	}
	claims, err := auth.ParseToken(cookie.Value)
	if err != nil {
		return model.User{}, false
	}
	user, err := h.accounts.GetByID(r.Context(), claims.UserID)
	if err != nil {
		if !errors.Is(err, repository.ErrNotFound) {
			log.Printf("web: load session user: %v", err)
		}
		return model.User{}, false
	}
	return user, true
}

func isEditor(role string) bool {
	return role == model.RoleLibrarian || role == model.RoleAdmin
}

// RequireEditor lets the request through only when the viewer may change the catalog.
// A visitor without a session is sent to the sign-in page; a signed-in reader gets 403.
func (h *Handler) RequireEditor(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		viewer := h.viewer(r)
		if viewer.CanEdit {
			next(w, r.WithContext(context.WithValue(r.Context(), viewerKey{}, viewer)))
			return
		}
		if viewer.SignedIn() {
			http.Error(w, "Your account cannot change the catalog. Ask an administrator for the librarian role.", http.StatusForbidden)
			return
		}

		target := "/login"
		if r.Method == http.MethodGet {
			target += "?next=" + url.QueryEscape(r.URL.RequestURI())
		}
		if isHTMX(r) {
			// htmx follows HX-Redirect with a full page load.
			w.Header().Set("HX-Redirect", target)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
	}
}

// LoginPage handles GET /login?next=.
func (h *Handler) LoginPage(w http.ResponseWriter, r *http.Request) {
	h.renderLogin(w, r, pages.LoginForm{Next: safeNext(r.URL.Query().Get("next"))}, http.StatusOK)
}

// Login handles POST /login. Unknown emails and wrong passwords get the same answer
// in the same time, so the form does not reveal which emails have accounts. Too many
// failures from one client get 429 with Retry-After.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	if h.accounts == nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form data", http.StatusBadRequest)
		return
	}
	form := pages.LoginForm{
		Email: strings.TrimSpace(r.FormValue("email")),
		Next:  safeNext(r.FormValue("next")),
	}

	ip := clientIP(r)
	if h.limiter != nil {
		if ok, wait := h.limiter.Allow(ip, form.Email); !ok {
			minutes := int(math.Ceil(wait.Minutes()))
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
			form.Error = "Too many failed sign-in attempts. Try again in " + strconv.Itoa(minutes) + " min."
			h.renderLogin(w, r, form, http.StatusTooManyRequests)
			return
		}
	}

	user, err := auth.Authenticate(r.Context(), h.accounts, form.Email, r.FormValue("password"))
	if errors.Is(err, auth.ErrInvalidCredentials) {
		if h.limiter != nil {
			h.limiter.Failed(ip, form.Email)
		}
		form.Error = "Invalid email or password."
		h.renderLogin(w, r, form, http.StatusUnauthorized)
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	if h.limiter != nil {
		h.limiter.Succeeded(ip, form.Email)
	}
	h.startSession(w, r, user, form.Next)
}

// startSession signs user in and opens next, or defaultNext when next is empty.
func (h *Handler) startSession(w http.ResponseWriter, r *http.Request, user model.User, next string) {
	token, err := auth.GenerateToken(user.ID, user.Role, sessionTTL)
	if err != nil {
		serverError(w, err)
		return
	}
	setSessionCookie(w, r, token, int(sessionTTL.Seconds()))
	if next == "" {
		next = defaultNext
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

// Logout handles POST /logout. It is a POST, so another site cannot sign a user out
// with a link or an image.
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	setSessionCookie(w, r, "", -1)
	http.Redirect(w, r, defaultNext, http.StatusSeeOther)
}

func (h *Handler) renderLogin(w http.ResponseWriter, r *http.Request, form pages.LoginForm, status int) {
	viewer := h.viewer(r)
	h.renderPage(w, r, pages.LoginPage(form, viewer), pages.LoginContent(form, viewer), status)
}

// setSessionCookie stores value; a negative maxAge deletes the cookie. HttpOnly keeps
// the token away from scripts and SameSite=Lax keeps it off cross-site form posts.
func setSessionCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
		SameSite: http.SameSiteLaxMode,
	})
}

// safeNext accepts only a local path, so the sign-in form cannot redirect to another
// site ("//evil.example", "/\evil.example", "https://evil.example"). Browsers read a
// backslash as a slash, and http.Redirect shortens "/./\evil.example" to
// "/\evil.example", so a backslash is not accepted anywhere.
func safeNext(raw string) string {
	if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") || strings.Contains(raw, `\`) {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" {
		return ""
	}
	return raw
}
