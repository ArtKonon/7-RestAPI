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

	jwt "github.com/golang-jwt/jwt/v5"

	"libratrack/internal/auth"
	"libratrack/internal/model"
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
	if got := lifetime(t, cookie.Value); got != 12*time.Hour {
		t.Fatalf("the token must expire with the cookie, but it is valid for %v", got)
	}
	return cookie.Value
}

// lifetime tells how long a new token is valid.
func lifetime(t *testing.T, token string) time.Duration {
	t.Helper()
	var claims jwt.RegisteredClaims
	if _, err := jwt.ParseWithClaims(token, &claims, func(*jwt.Token) (any, error) { return []byte(jwtSecret), nil }); err != nil {
		t.Fatalf("read the token: %v", err)
	}
	return claims.ExpiresAt.Sub(claims.IssuedAt.Time)
}

func TestLoginStartsSessionAndRedirects(t *testing.T) {
	p := newProduct(t)
	p.account("librarian@example.com", model.RoleLibrarian)

	var token string
	for range auth.SignInFailuresPerAccount + 1 { // only failures count
		token = session(t, p.submit("", "/login", loginForm("  Librarian@Example.com ", password, "/books/new")), "/books/new")
	}

	for _, path := range []string{"/", "/books"} {
		page := p.open(token, path).Body.String()
		if !strings.Contains(page, "librarian@example.com (librarian)") || !strings.Contains(page, `method="post" action="/logout"`) {
			t.Errorf("%s: want the signed-in user and a sign-out button: %s", path, page)
		}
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

// The API refuses the same registrations with the same texts. The form makes a sentence of
// the text, and only the form asks for the password twice.
func TestRegisterShowsFormErrors(t *testing.T) {
	p := newProduct(t)
	p.account("librarian@example.com", model.RoleLibrarian)
	tooLong := strings.Repeat("x", 73)
	tests := []struct {
		name    string
		form    url.Values
		status  int
		code    string // of the API
		message string
	}{
		{"passwords differ", registrationForm("new@example.com", password, "another password", ""), 422, "", "The passwords do not match."},
		{"malformed email", registrationForm("not-an-email", password, password, ""), 422, "validation_error", "Enter a valid email address, for example name@example.com."},
		{"short password", registrationForm("new@example.com", "short-1", "short-1", ""), 422, "validation_error", "Use a password of at least 8 characters."},
		{"password over 72 bytes", registrationForm("new@example.com", tooLong, tooLong, ""), 422, "validation_error", "This password is too long. Use at most 72 bytes; a letter outside the English alphabet takes 2 to 4."},
		{"taken email", registrationForm("Librarian@Example.com", password, password, ""), 409, "duplicate_email", "An account with this email already exists."},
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

			if tt.code == "" {
				return
			}
			res = p.send("", "POST", "/api/v1/auth/register", credentials(tt.form.Get("email"), tt.form.Get("password")))
			text := strings.ToLower(tt.message[:1]) + strings.TrimSuffix(tt.message[1:], ".")
			if want := `{"error":{"code":"` + tt.code + `","message":"` + text + `"}}`; res.Code != tt.status || res.Body.String() != want {
				t.Fatalf("the API: got %d %s, want %d %s", res.Code, res.Body.String(), tt.status, want)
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

// Signing out must work also when the database is down: the user may leave the computer.
// Here a query for the user of the session would be a 500.
func TestLogoutClearsSession(t *testing.T) {
	p := newProductWithoutDB(t)
	token := newToken(t, jwtSecret, 1)
	for proto, secure := range map[string]bool{"http": false, "https": true} {
		req := httptest.NewRequest(http.MethodPost, "/logout", nil)
		req.Header.Set("X-Forwarded-Proto", proto)
		res := p.browse(token, req)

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
	want := map[int]int{401: auth.SignInFailuresPerAccount, 429: 20 - auth.SignInFailuresPerAccount}
	if !maps.Equal(got, want) {
		t.Fatalf("status codes %v, want %v: the server checked another number of passwords", got, want)
	}

	// Even the right password is not checked now, and it does not end the block.
	for range 2 {
		res := p.submit("", "/login", loginForm("librarian@example.com", password, ""))
		if res.Code != http.StatusTooManyRequests || res.Header().Get("Retry-After") == "" || len(res.Result().Cookies()) != 0 {
			t.Fatalf("status %d, Retry-After %q; want 429 with Retry-After and no session", res.Code, res.Header().Get("Retry-After"))
		}
		if !strings.Contains(res.Body.String(), "Too many sign-in attempts from your network. Try again in 15 min.") {
			t.Fatalf("the form must say why it refuses: %s", res.Body.String())
		}
	}
}

func TestRegisterIsLimitedPerAddress(t *testing.T) {
	p := newProduct(t)
	const extra = 4
	got := together(auth.RegistrationsPerAddress+extra, func(i int) *httptest.ResponseRecorder {
		email := fmt.Sprintf("reader-%d@example.com", i)
		if i%2 == 0 {
			return p.send("", "POST", "/api/v1/auth/register", fmt.Sprintf(`{"email":%q,"password":%q}`, email, password))
		}
		return p.submit("", "/register", registrationForm(email, password, password, ""))
	})
	if created := got[201] + got[303]; created != auth.RegistrationsPerAddress || got[429] != extra {
		t.Fatalf("status codes %v; want %d new accounts and %d refusals", got, auth.RegistrationsPerAddress, extra)
	}

	res := p.submit("", "/register", registrationForm("late@example.com", password, password, ""))
	body := res.Body.String()
	if res.Code != http.StatusTooManyRequests || res.Header().Get("Retry-After") == "" {
		t.Fatalf("status %d, Retry-After %q; want 429 with Retry-After", res.Code, res.Header().Get("Retry-After"))
	}
	if !strings.Contains(body, "Too many registration attempts from your network. Try again in 60 min.") || !strings.Contains(body, `value="late@example.com"`) {
		t.Fatalf("the form must say why it refuses and keep the email: %s", body)
	}
	if res := p.submit("", "/register", registrationForm("not-an-email", password, password, "")); res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid email: status %d, want 422 also when the limit is used up", res.Code)
	}
	if res := p.submit("", "/login", loginForm("late@example.com", password, "")); res.Code != http.StatusUnauthorized {
		t.Fatalf("sign in after a refused registration: status %d, want 401, because there is no account", res.Code)
	}
}

// Without a limit net/http reads a form of up to 10 MB into memory for every request. A
// refused form must stop there: no page may follow the refusal.
func TestFormsAreLimitedInSize(t *testing.T) {
	p := newProductWithoutDB(t)
	large := url.Values{"email": {strings.Repeat("a", 1<<20)}}
	for _, path := range []string{"/login", "/register", "/books", "/books/1", "/authors/1"} {
		res := p.submit("", path, large)
		if res.Code != http.StatusRequestEntityTooLarge || res.Body.String() != "The form is too large. Shorten the text and send it again." {
			t.Errorf("%s: got %d %q, want only the refusal with 413", path, res.Code, res.Body.String())
		}
	}

	broken := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("email=%zz"))
	broken.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if res := p.browse("", broken); res.Code != http.StatusBadRequest || res.Body.String() != "invalid form data" {
		t.Errorf("a broken form: got %d %q, want only the refusal with 400", res.Code, res.Body.String())
	}
}

// TestAccessToEveryRoute checks who may use a page. This test checks what a browser gets,
// and that a refused request stops there.
func TestRequireEditor(t *testing.T) {
	p, librarian := newLibrary(t, 1)
	_, reader := p.account("reader@example.com", model.RoleReader)
	second, _ := p.account("second@example.com", model.RoleLibrarian)
	forged := newToken(t, "another-secret-0123456789abcdef0123456789", second)
	removed := newToken(t, jwtSecret, 999999)
	tests := []struct {
		name     string
		token    string
		status   int
		location string
	}{
		{name: "a session with a wrong signature is a visitor", token: forged, status: 303, location: "/login?next=%2Fbooks%2F1%2Fedit"},
		{name: "a removed account is a visitor", token: removed, status: 303, location: "/login?next=%2Fbooks%2F1%2Fedit"},
		{name: "a reader is refused", token: reader, status: 403},
		{name: "a librarian gets the form", token: librarian, status: 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := p.open(tt.token, "/books/1/edit")
			if res.Code != tt.status || res.Header().Get("Location") != tt.location {
				t.Fatalf("got %d to %q, want %d to %q", res.Code, res.Header().Get("Location"), tt.status, tt.location)
			}
			if page := strings.Contains(res.Body.String(), "<html"); page != (tt.status == 200) {
				t.Fatalf("the answer %d has a page: %v", res.Code, page)
			}
		})
	}

	before := p.catalog()
	for token, want := range map[string]string{
		forged: "", // a redirect
		reader: "Your account cannot change the catalog. Ask an administrator for the librarian role.",
	} {
		for _, res := range []*httptest.ResponseRecorder{
			p.submit(token, "/books", bookForm("Stolen", "stolen", "Author 001")),
			p.submit(token, "/books/1", bookForm("Stolen", "stolen", "Author 001")),
			p.submit(token, "/authors/1", url.Values{"name": {"Stolen"}}),
			p.browse(token, httptest.NewRequest(http.MethodDelete, "/books/1", nil)),
		} {
			if res.Body.String() != want {
				t.Errorf("a refused change: got %d %q, want only %q", res.Code, res.Body.String(), want)
			}
		}
	}
	if after := p.catalog(); after != before {
		t.Errorf("a refused request changed the catalog\nfrom %s\nto   %s", before, after)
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
