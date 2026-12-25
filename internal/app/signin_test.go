package app_test

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"libratrack/internal/auth"
	"libratrack/internal/model"
	"libratrack/internal/ratelimit"
)

func loginForm(email, password, next string) url.Values {
	return url.Values{"email": {email}, "password": {password}, "next": {next}}
}

func registrationForm(email, password, repeated, next string) url.Values {
	return url.Values{"email": {email}, "password": {password}, "password_confirm": {repeated}, "next": {next}}
}

// session checks that the answer signs the user in and opens the page next. It returns
// the token in the session cookie.
func session(t *testing.T, res *httptest.ResponseRecorder, next string) string {
	t.Helper()
	cookies := res.Result().Cookies()
	if res.Code != http.StatusSeeOther || res.Header().Get("Location") != next || len(cookies) != 1 {
		t.Fatalf("got %d to %q with the cookies %v, want 303 to %s with a session: %s",
			res.Code, res.Header().Get("Location"), cookies, next, res.Body.String())
	}
	cookie := cookies[0]
	if cookie.Name != sessionCookie || cookie.Path != "/" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.MaxAge != 12*60*60 {
		t.Fatalf("the session cookie must be HttpOnly, SameSite=Lax and hold for every page for 12 hours: %+v", cookie)
	}
	if claims, err := auth.ParseToken(cookie.Value); err != nil || claims.ExpiresAt.Sub(claims.IssuedAt.Time) != 12*time.Hour {
		t.Fatalf("the token must expire with the cookie, got %+v, %v", claims, err)
	}
	return cookie.Value
}

func TestLoginStartsSessionAndRedirects(t *testing.T) {
	p := newProduct(t)
	p.account("librarian@example.com", model.RoleLibrarian)

	var token string
	for range ratelimit.LoginFailuresPerAccount + 1 { // only failures count
		token = session(t, p.submit("", "/login", loginForm("  Librarian@Example.com ", password, "/books/new")), "/books/new")
	}

	page := p.open(token, "/books").Body.String()
	if !strings.Contains(page, "librarian@example.com (librarian)") || !strings.Contains(page, `method="post" action="/logout"`) {
		t.Fatalf("want the signed-in user and a sign-out button: %s", page)
	}
}

func TestRegisterCreatesReaderAndSignsIn(t *testing.T) {
	p := newProduct(t)

	token := session(t, p.submit("", "/register", registrationForm(" New@Example.com ", password, password, "/authors")), "/authors")

	page := p.open(token, "/books").Body.String()
	if !strings.Contains(page, "new@example.com (reader)") || strings.Contains(page, `href="/books/new"`) {
		t.Fatalf("want a signed-in reader without the button for a new book: %s", page)
	}
}

func TestLoginRejectsBadCredentialsTheSameWay(t *testing.T) {
	p := newProduct(t)
	p.account("librarian@example.com", model.RoleLibrarian)
	for name, form := range map[string]url.Values{
		"unknown email":   loginForm("nobody@example.com", password, ""),
		"wrong password":  loginForm("librarian@example.com", "wrong password", ""),
		"malformed email": loginForm("not-an-email", password, ""),
	} {
		t.Run(name, func(t *testing.T) {
			res := p.submit("", "/login", form)

			body := res.Body.String()
			if res.Code != http.StatusUnauthorized || !strings.Contains(body, "Invalid email or password.") {
				t.Fatalf("status %d, want 401 with the general error: %s", res.Code, body)
			}
			if len(res.Result().Cookies()) != 0 {
				t.Fatal("a failed sign-in must not set a cookie")
			}
			if !strings.Contains(body, `value="`+form.Get("email")+`"`) || strings.Contains(body, form.Get("password")) {
				t.Fatalf("the form must keep the email and drop the password: %s", body)
			}
		})
	}
}

func TestRegisterShowsFormErrors(t *testing.T) {
	p := newProduct(t)
	p.account("librarian@example.com", model.RoleLibrarian)
	tooLong := strings.Repeat("x", 73)
	tests := []struct {
		name    string
		form    url.Values
		status  int
		message string
	}{
		{"passwords differ", registrationForm("new@example.com", password, "another password", ""), 422, "The passwords do not match."},
		{"malformed email", registrationForm("not-an-email", password, password, ""), 422, "Enter a valid email address"},
		{"short password", registrationForm("new@example.com", "short-1", "short-1", ""), 422, "Use a password of at least 8 characters."},
		{"password over 72 bytes", registrationForm("new@example.com", tooLong, tooLong, ""), 422, "This password is too long."},
		{"taken email", registrationForm("Librarian@Example.com", password, password, ""), 409, "An account with this email already exists."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := p.submit("", "/register", tt.form)

			// ">" ends the tag before the message: an attribute of the form has the first
			// message too.
			body := res.Body.String()
			if res.Code != tt.status || !strings.Contains(body, ">"+tt.message) {
				t.Fatalf("got %d, want %d with %q: %s", res.Code, tt.status, tt.message, body)
			}
			if len(res.Result().Cookies()) != 0 {
				t.Fatal("a rejected registration must not start a session")
			}
			if !strings.Contains(body, `value="`+tt.form.Get("email")+`"`) || strings.Contains(body, tt.form.Get("password")) {
				t.Fatalf("the form must keep the email and drop the passwords: %s", body)
			}
		})
	}
}

// The two account pages link to each other and keep the page that the visitor came from.
func TestAccountPageStates(t *testing.T) {
	p := newProduct(t)
	_, reader := p.account("reader@example.com", model.RoleReader)
	for path, wants := range map[string][]string{
		"/login?next=%2Fauthors":    {`action="/login"`, `href="/register?next=%2Fauthors"`},
		"/register?next=%2Fauthors": {`action="/register"`, `href="/login?next=%2Fauthors"`},
	} {
		visitor := p.open("", path).Body.String()
		for _, want := range wants {
			if !strings.Contains(visitor, want) {
				t.Errorf("%s has no %s: %s", path, want, visitor)
			}
		}
		signedIn := p.open(reader, path).Body.String()
		if !strings.Contains(signedIn, "igned in as reader@example.com") || strings.Contains(signedIn, wants[0]) {
			t.Errorf("%s: a signed-in user must see the account, not the form: %s", path, signedIn)
		}
	}

	_, librarian := p.account("librarian@example.com", model.RoleLibrarian)
	const hint = "Ask an administrator for the librarian role to change it."
	if !strings.Contains(p.open(reader, "/login").Body.String(), hint) || strings.Contains(p.open(librarian, "/login").Body.String(), hint) {
		t.Error("the page must tell a reader, and only a reader, how to get the librarian role")
	}
}

// http.Redirect cleans the path ("/./x" becomes "/x"), and browsers read "/\" as "//".
// So the Location header is checked here, not only the result of safeNext.
func TestSignInNeverRedirectsToAnotherSite(t *testing.T) {
	p := newProduct(t)
	p.account("reader@example.com", model.RoleReader)
	for i, next := range []string{`/./\evil.example`, `/a/../\evil.example`, "//evil.example", "https://evil.example"} {
		session(t, p.submit("", "/login", loginForm("reader@example.com", password, next)), "/books")
		session(t, p.submit("", "/register", registrationForm(fmt.Sprintf("new-%d@example.com", i), password, password, next)), "/books")
	}
}

func TestLogoutClearsSession(t *testing.T) {
	p := newProductWithoutDB(t)
	for proto, secure := range map[string]bool{"http": false, "https": true} {
		req := httptest.NewRequest(http.MethodPost, "/logout", nil)
		req.Header.Set("X-Forwarded-Proto", proto)
		res := p.browse("", req)

		cookies := res.Result().Cookies()
		if res.Code != http.StatusSeeOther || res.Header().Get("Location") != "/books" || len(cookies) != 1 {
			t.Fatalf("got %d to %q with the cookies %v, want 303 to /books with one cookie", res.Code, res.Header().Get("Location"), cookies)
		}
		if cookies[0].Name != sessionCookie || cookies[0].MaxAge >= 0 || cookies[0].Secure != secure {
			t.Fatalf("%s: the session cookie must be deleted, with Secure %v: %+v", proto, secure, cookies[0])
		}
	}
}

// together sends count requests at the same time and counts the status codes.
func together(count int, request func(i int) *httptest.ResponseRecorder) map[int]int {
	start := make(chan struct{})
	codes := make(chan int, count)
	for i := range count {
		go func() {
			<-start
			codes <- request(i).Code
		}()
	}
	close(start)
	out := map[int]int{}
	for range count {
		out[<-codes]++
	}
	return out
}

// The API and the form count the same failures, and guesses that come together do not
// get around the limit.
func TestLoginLimitHoldsForParallelGuesses(t *testing.T) {
	p := newProduct(t)
	p.account("librarian@example.com", model.RoleLibrarian)
	got := together(20, func(i int) *httptest.ResponseRecorder {
		if i%2 == 0 {
			return p.send("", "POST", "/api/v1/auth/login", `{"email":"librarian@example.com","password":"wrong password"}`)
		}
		return p.submit("", "/login", loginForm("librarian@example.com", "wrong password", ""))
	})
	want := map[int]int{401: ratelimit.LoginFailuresPerAccount, 429: 20 - ratelimit.LoginFailuresPerAccount}
	if !maps.Equal(got, want) {
		t.Fatalf("status codes %v, want %v: the server checked another number of passwords", got, want)
	}

	// Even the right password is not checked now, and it does not end the block.
	for range 2 {
		res := p.submit("", "/login", loginForm("librarian@example.com", password, ""))
		if res.Code != http.StatusTooManyRequests || res.Header().Get("Retry-After") == "" || len(res.Result().Cookies()) != 0 {
			t.Fatalf("status %d, Retry-After %q; want 429 with Retry-After and no session", res.Code, res.Header().Get("Retry-After"))
		}
		if !strings.Contains(res.Body.String(), "Too many sign-in attempts from your network.") {
			t.Fatalf("the form must say why it refuses: %s", res.Body.String())
		}
	}
}

func TestRegisterIsLimitedPerAddress(t *testing.T) {
	p := newProduct(t)
	// A typo does not count.
	for range ratelimit.RegistrationsPerIP {
		if res := p.submit("", "/register", registrationForm("not-an-email", password, password, "")); res.Code != http.StatusUnprocessableEntity {
			t.Fatalf("invalid email: status %d, want 422", res.Code)
		}
	}

	const extra = 4
	got := together(ratelimit.RegistrationsPerIP+extra, func(i int) *httptest.ResponseRecorder {
		email := fmt.Sprintf("reader-%d@example.com", i)
		if i%2 == 0 {
			return p.send("", "POST", "/api/v1/auth/register", fmt.Sprintf(`{"email":%q,"password":%q}`, email, password))
		}
		return p.submit("", "/register", registrationForm(email, password, password, ""))
	})
	if created := got[201] + got[303]; created != ratelimit.RegistrationsPerIP || got[429] != extra {
		t.Fatalf("status codes %v; want %d new accounts and %d refusals", got, ratelimit.RegistrationsPerIP, extra)
	}

	res := p.submit("", "/register", registrationForm("late@example.com", password, password, ""))
	body := res.Body.String()
	if res.Code != http.StatusTooManyRequests || res.Header().Get("Retry-After") == "" {
		t.Fatalf("status %d, Retry-After %q; want 429 with Retry-After", res.Code, res.Header().Get("Retry-After"))
	}
	if !strings.Contains(body, "Too many registration attempts from your network.") || !strings.Contains(body, `value="late@example.com"`) {
		t.Fatalf("the form must say why it refuses and keep the email: %s", body)
	}
	if res := p.submit("", "/login", loginForm("late@example.com", password, "")); res.Code != http.StatusUnauthorized {
		t.Fatalf("sign in after a refused registration: status %d, want 401, because there is no account", res.Code)
	}
}

// Without a limit net/http reads a form of up to 10 MB into memory for every request.
func TestFormsAreLimitedInSize(t *testing.T) {
	p, librarian := newLibrary(t, 1)
	large := url.Values{"email": {strings.Repeat("a", 2<<20)}}
	for _, path := range []string{"/login", "/register", "/books", "/books/1", "/authors/1"} {
		if res := p.submit(librarian, path, large); res.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s: status %d, want 413", path, res.Code)
		}
	}
}

// TestAccessToEveryRoute checks who may use a page. This test checks what a browser gets.
func TestRequireEditor(t *testing.T) {
	p, librarian := newLibrary(t, 1)
	_, reader := p.account("reader@example.com", model.RoleReader)
	t.Setenv("JWT_SECRET", "another-secret-0123456789abcdef0123456789")
	_, forged := p.account("second@example.com", model.RoleLibrarian)
	t.Setenv("JWT_SECRET", "app-test-secret-0123456789abcdef")

	tests := []struct {
		name     string
		token    string
		status   int
		location string
	}{
		{name: "a session with a wrong signature is a visitor", token: forged, status: 303, location: "/login?next=%2Fbooks%2F1%2Fedit"},
		{name: "a reader is refused", token: reader, status: 403},
		{name: "a librarian gets the form", token: librarian, status: 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := p.open(tt.token, "/books/1/edit")
			if res.Code != tt.status || res.Header().Get("Location") != tt.location {
				t.Fatalf("got %d to %q, want %d to %q", res.Code, res.Header().Get("Location"), tt.status, tt.location)
			}
		})
	}
}

func TestBooksPageShowsEditActionsOnlyToEditors(t *testing.T) {
	p, librarian := newLibrary(t, 1)
	_, reader := p.account("reader@example.com", model.RoleReader)
	for _, tt := range []struct {
		name, token, wantText string
		canEdit               bool
	}{
		{name: "visitor", wantText: `href="/login"`},
		{name: "reader", token: reader, wantText: "reader@example.com (reader)"},
		{name: "librarian", token: librarian, wantText: "librarian@example.com (librarian)", canEdit: true},
	} {
		books, authors := p.open(tt.token, "/books").Body.String(), p.open(tt.token, "/authors").Body.String()
		if !strings.Contains(books, tt.wantText) || !strings.Contains(authors, tt.wantText) {
			t.Errorf("%s: the navigation has no %s: %s", tt.name, tt.wantText, books)
		}
		for _, action := range []string{
			`<th>Actions</th>`, `href="/books/new"`, `href="/books/1/edit"`,
			`hx-delete="/books/1" hx-confirm="Delete this book?`, `hx-target="closest tr" hx-swap="outerHTML"`,
		} {
			if strings.Contains(books, action) != tt.canEdit {
				t.Errorf("%s: the book list shows %s = %v, want %v", tt.name, action, !tt.canEdit, tt.canEdit)
			}
		}
		for _, action := range []string{`<th>Actions</th>`, `href="/authors/1/edit"`} {
			if strings.Contains(authors, action) != tt.canEdit {
				t.Errorf("%s: the author list shows %s = %v, want %v", tt.name, action, !tt.canEdit, tt.canEdit)
			}
		}
	}
}
