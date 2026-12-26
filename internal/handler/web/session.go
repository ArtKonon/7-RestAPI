package web

import (
	"cmp"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"libratrack/internal/auth"
	"libratrack/internal/model"
	"libratrack/web/templates"
)

const (
	sessionCookieName = "libratrack_session"
	// sessionTTL is shorter than the API token lifetime: a browser is easier to leave
	// signed in on a shared computer.
	sessionTTL = 12 * time.Hour
	// defaultNext is opened after sign-in and sign-out.
	defaultNext = "/books"
	// viewerKey is the key of the templates.Viewer in the gin context.
	viewerKey = "viewer"
)

// Session is middleware that finds out who sends the request. The session cookie holds the
// same kind of token as the API uses. Without a valid one the user is a visitor.
func (h *Handler) Session(c *gin.Context) {
	token, _ := c.Cookie(sessionCookieName)
	user, err := h.Auth.UserByToken(c.Request.Context(), token)
	if errors.Is(err, auth.ErrUnauthorized) {
		return
	}
	if err != nil {
		c.Abort()
		sendError(c, err)
		return
	}
	c.Set(viewerKey, templates.Viewer{Email: user.Email, Role: user.Role})
}

// viewer returns who sends the request. A visitor without a session is an empty Viewer.
func viewer(c *gin.Context) templates.Viewer {
	value, _ := c.Get(viewerKey)
	viewer, _ := value.(templates.Viewer)
	return viewer
}

// RequireSignIn is middleware that sends a visitor to the sign-in page.
func RequireSignIn(c *gin.Context) {
	if viewer(c).SignedIn() {
		return
	}
	c.Abort()
	target := "/login"
	if c.Request.Method == http.MethodGet {
		target += "?next=" + url.QueryEscape(c.Request.URL.RequestURI())
	}
	if c.GetHeader("HX-Request") == "true" {
		// htmx follows HX-Redirect with a full page load.
		c.Header("HX-Redirect", target)
		c.Status(http.StatusUnauthorized)
		return
	}
	c.Redirect(http.StatusSeeOther, target)
}

// RequireEditor is middleware that lets only librarians and admins through; a reader gets
// 403. It runs after RequireSignIn.
func RequireEditor(c *gin.Context) {
	if !viewer(c).CanEdit() {
		c.Abort()
		c.String(http.StatusForbidden, "Your account cannot change the catalog. Ask an administrator for the librarian role.")
	}
}

// LoginPage handles GET /login?next=.
func (h *Handler) LoginPage(c *gin.Context) {
	form := templates.AccountForm{Next: safeNext(c.Query("next"))}
	render(c, http.StatusOK, templates.LoginPage(form, "", viewer(c)))
}

// Login handles POST /login. A refused form is shown again with the reason and without the
// password.
func (h *Handler) Login(c *gin.Context) {
	form := readAccountForm(c)
	user, err := h.Auth.SignIn(c.Request.Context(), c.ClientIP(), form.Email, c.PostForm("password"))
	if err != nil {
		problem, status := explain(c, err)
		render(c, status, templates.LoginPage(form, problem, viewer(c)))
		return
	}
	h.startSession(c, user, form.Next)
}

// Logout handles POST /logout. It ends every sign-in of the account, not only this one. This
// browser always forgets the session, also when the database fails: the user may leave the
// computer. It is a POST, so another site cannot sign a user out with a link or an image.
func (h *Handler) Logout(c *gin.Context) {
	setSessionCookie(c, "", -1)
	token, _ := c.Cookie(sessionCookieName)
	if err := h.Auth.SignOut(c.Request.Context(), token); err != nil {
		_, status := explain(c, err)
		c.String(status, "You are signed out in this browser. The server could not end your other sign-ins: sign in and sign out again.")
		return
	}
	c.Redirect(http.StatusSeeOther, defaultNext)
}

// readAccountForm reads what the sign-in and the registration form have in common. The
// passwords are not in it, because a refused form is shown again.
func readAccountForm(c *gin.Context) templates.AccountForm {
	return templates.AccountForm{
		Email: strings.TrimSpace(c.PostForm("email")),
		Next:  safeNext(c.PostForm("next")),
	}
}

// startSession signs user in and opens next, or defaultNext when next is empty.
func (h *Handler) startSession(c *gin.Context, user model.User, next string) {
	token, err := h.Auth.Token(user, sessionTTL)
	if err != nil {
		sendError(c, err)
		return
	}
	setSessionCookie(c, token, int(sessionTTL.Seconds()))
	c.Redirect(http.StatusSeeOther, cmp.Or(next, defaultNext))
}

// setSessionCookie stores value; a negative maxAge deletes the cookie. HttpOnly keeps
// the token away from scripts and SameSite=Lax keeps it off cross-site form posts.
func setSessionCookie(c *gin.Context, value string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     sessionCookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https",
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
