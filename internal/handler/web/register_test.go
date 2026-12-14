package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"libratrack/internal/model"
	"libratrack/internal/ratelimit"
	"libratrack/internal/repository"
)

func registrationForm(email, pass, confirm, next string) url.Values {
	return url.Values{"email": {email}, "password": {pass}, "password_confirm": {confirm}, "next": {next}}
}

func TestRegisterCreatesReaderAndSignsIn(t *testing.T) {
	accounts := newAccounts(t)
	h := NewHandler(repository.NewInMemoryBookRepository(), WithAccounts(accounts), WithEditorsOnly(true))
	res := httptest.NewRecorder()

	h.Register(res, postForm("/register", registrationForm(" New@Example.com ", "new-password-1", "new-password-1", "/authors")))

	if res.Code != http.StatusSeeOther || res.Header().Get("Location") != "/authors" {
		t.Fatalf("got %d to %q, want 303 to /authors; body %s", res.Code, res.Header().Get("Location"), res.Body.String())
	}
	user, err := accounts.GetByEmail(t.Context(), "new@example.com")
	if err != nil || user.Role != model.RoleReader {
		t.Fatalf("want a stored reader account, got %+v, %v", user, err)
	}
	cookies := res.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != sessionCookieName || !cookies[0].HttpOnly {
		t.Fatalf("want one HttpOnly session cookie, got %+v", cookies)
	}

	page := httptest.NewRecorder()
	h.ListBooksPage(page, withCookie(httptest.NewRequest(http.MethodGet, "/books", nil), cookies[0]))
	body := page.Body.String()
	if !strings.Contains(body, "new@example.com (reader)") || strings.Contains(body, `href="/books/new"`) {
		t.Fatalf("expected a signed-in reader without the add button, got: %s", body)
	}
}

func TestRegisterShowsFormErrors(t *testing.T) {
	h := NewHandler(repository.NewInMemoryBookRepository(), WithAccounts(newAccounts(t)))
	tooLong := strings.Repeat("x", 73)
	tests := []struct {
		name    string
		form    url.Values
		status  int
		message string
	}{
		{
			name:   "passwords differ",
			form:   registrationForm("new@example.com", "new-password-1", "new-password-2", ""),
			status: http.StatusUnprocessableEntity, message: "The passwords do not match.",
		},
		{
			name:   "malformed email",
			form:   registrationForm("not-an-email", "new-password-1", "new-password-1", ""),
			status: http.StatusUnprocessableEntity, message: "Enter a valid email address",
		},
		{
			name:   "short password",
			form:   registrationForm("new@example.com", "short-1", "short-1", ""),
			status: http.StatusUnprocessableEntity, message: "at least 8 characters",
		},
		{
			name:   "password over 72 bytes",
			form:   registrationForm("new@example.com", tooLong, tooLong, ""),
			status: http.StatusUnprocessableEntity, message: "This password is too long.",
		},
		{
			name:   "taken email",
			form:   registrationForm("Librarian@Example.com", "new-password-1", "new-password-1", ""),
			status: http.StatusConflict, message: "An account with this email already exists.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := httptest.NewRecorder()

			h.Register(res, postForm("/register", tt.form))

			body := res.Body.String()
			if res.Code != tt.status || !strings.Contains(body, tt.message) {
				t.Fatalf("got %d, want %d with %q; body: %s", res.Code, tt.status, tt.message, body)
			}
			if len(res.Result().Cookies()) != 0 {
				t.Fatal("a rejected registration must not start a session")
			}
			if !strings.Contains(body, `value="`+tt.form.Get("email")+`"`) || strings.Contains(body, tt.form.Get("password")) {
				t.Fatalf("the form must keep the email and drop the passwords, got: %s", body)
			}
		})
	}
}

// next must stay a local path: a link to another site opens the default page instead.
func TestRegisterIgnoresForeignNext(t *testing.T) {
	h := NewHandler(repository.NewInMemoryBookRepository(), WithAccounts(newAccounts(t)))
	res := httptest.NewRecorder()

	h.Register(res, postForm("/register", registrationForm("new@example.com", "new-password-1", "new-password-1", "//evil.example")))

	if res.Code != http.StatusSeeOther || res.Header().Get("Location") != defaultNext {
		t.Fatalf("got %d to %q, want 303 to %s", res.Code, res.Header().Get("Location"), defaultNext)
	}
}

func TestRegisterPageStates(t *testing.T) {
	accounts := newAccounts(t)
	h := NewHandler(repository.NewInMemoryBookRepository(), WithAccounts(accounts))

	anonymous := httptest.NewRecorder()
	h.RegisterPage(anonymous, httptest.NewRequest(http.MethodGet, "/register?next=%2Fauthors", nil))
	body := anonymous.Body.String()
	for _, want := range []string{`action="/register"`, `name="password_confirm"`, `href="/login?next=%2Fauthors"`, `value="/authors"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("the registration page must contain %s, got: %s", want, body)
		}
	}

	signedIn := httptest.NewRecorder()
	cookie := signIn(t, h, "reader@example.com")
	h.RegisterPage(signedIn, withCookie(httptest.NewRequest(http.MethodGet, "/register", nil), cookie))
	if body := signedIn.Body.String(); !strings.Contains(body, "You are signed in as reader@example.com") || strings.Contains(body, `action="/register"`) {
		t.Fatalf("a signed-in visitor must see the account, not the form, got: %s", body)
	}

	login := httptest.NewRecorder()
	h.LoginPage(login, httptest.NewRequest(http.MethodGet, "/login?next=%2Fauthors", nil))
	if body := login.Body.String(); !strings.Contains(body, `href="/register?next=%2Fauthors"`) {
		t.Fatalf("the sign-in page must link to registration, got: %s", body)
	}
}

func TestRegisterWithoutAccountsIsNotAvailable(t *testing.T) {
	h := NewHandler(repository.NewInMemoryBookRepository())

	res := httptest.NewRecorder()
	h.Register(res, postForm("/register", registrationForm("a@example.com", "new-password-1", "new-password-1", "")))
	if res.Code != http.StatusNotFound {
		t.Fatalf("POST /register without accounts: status %d, want 404", res.Code)
	}

	page := httptest.NewRecorder()
	h.RegisterPage(page, httptest.NewRequest(http.MethodGet, "/register", nil))
	if body := page.Body.String(); !strings.Contains(body, "Registration is not available") || strings.Contains(body, `action="/register"`) {
		t.Fatalf("expected an explanation instead of the form, got: %s", body)
	}
}

func TestRegisterIsLimitedPerAddress(t *testing.T) {
	accounts := newAccounts(t)
	registrations := ratelimit.NewRegistrationLimiter()
	h := NewHandler(repository.NewInMemoryBookRepository(), WithAccounts(accounts), WithRegistrationLimiter(registrations))
	// httptest requests come from 192.0.2.1.
	for i := 1; i < ratelimit.RegistrationsPerIP; i++ {
		registrations.Attempted("192.0.2.1")
	}
	register := func(email string) *httptest.ResponseRecorder {
		res := httptest.NewRecorder()
		h.Register(res, postForm("/register", registrationForm(email, "new-password-1", "new-password-1", "")))
		return res
	}

	// A typo does not count; the last allowed registration does.
	if res := register("not-an-email"); res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid email: status %d, want 422", res.Code)
	}
	if res := register("last@example.com"); res.Code != http.StatusSeeOther {
		t.Fatalf("last allowed registration: status %d, body %s", res.Code, res.Body.String())
	}
	res := register("blocked@example.com")
	if res.Code != http.StatusTooManyRequests || res.Header().Get("Retry-After") == "" {
		t.Fatalf("status %d, Retry-After %q; want 429 with Retry-After", res.Code, res.Header().Get("Retry-After"))
	}
	body := res.Body.String()
	if !strings.Contains(body, "Too many registration attempts from your network.") || !strings.Contains(body, `value="blocked@example.com"`) {
		t.Fatalf("expected the message and the kept email, got: %s", body)
	}
	if _, err := accounts.GetByEmail(t.Context(), "blocked@example.com"); err == nil {
		t.Fatal("a blocked registration must not create an account")
	}
}
