package app_test

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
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

func passwordForm(current, password, repeated string) url.Values {
	return url.Values{"current_password": {current}, "password": {password}, "password_confirm": {repeated}}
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
		"/login?next=%2Fauthors":    {`action="/login"`, `href="/register?next=%2Fauthors"`, "Forgot your password? Ask an administrator for a temporary one."},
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

// The browser must forget the session also when the database is down: the user may leave the
// computer. The other sign-ins go on then, and the user must know it.
func TestLogoutClearsSession(t *testing.T) {
	p := newProduct(t)
	_, ann := p.account("ann@example.com", model.RoleReader)
	p.exec("DROP TABLE users CASCADE")
	for _, tt := range []struct {
		name, token, proto string
		status             int
		location, body     string
	}{
		{"a session", ann, "https", 500, "", "You are signed out in this browser. The server could not end your other sign-ins: sign in and sign out again."},
		{"a forged session", newToken(t, "another-secret-0123456789abcdef", 1), "http", 303, "/books", ""}, // it has nothing to end
		{"no session", "", "http", 303, "/books", ""},
	} {
		req := httptest.NewRequest(http.MethodPost, "/logout", nil)
		req.Header.Set("X-Forwarded-Proto", tt.proto)
		res := p.browse(tt.token, req)

		if res.Code != tt.status || res.Header().Get("Location") != tt.location || res.Body.String() != tt.body {
			t.Errorf("%s: got %d to %q with %q, want %d to %q with %q", tt.name, res.Code, res.Header().Get("Location"), res.Body.String(), tt.status, tt.location, tt.body)
		}
		// A browser deletes a cookie only when the name and the path are the same.
		cookies := res.Result().Cookies()
		if len(cookies) != 1 || cookies[0].Name != sessionCookie || cookies[0].Path != "/" || cookies[0].MaxAge >= 0 || cookies[0].Secure != (tt.proto == "https") {
			t.Errorf("%s: the session cookie must be deleted, with Secure for https only: %v", tt.name, cookies)
		}
	}
}

// A stranger can have a copy of a session: from a shared computer, a lost phone or a log
// file. Each of these steps must end every sign-in of the reader at once, and nobody else's.
// Only the client that sets a new password goes on, with a new token.
func TestNewPasswordAndSignOutEndEverySignIn(t *testing.T) {
	p := newProduct(t)
	id, _ := p.account("ann@example.com", model.RoleReader)
	_, admin := p.account("admin@example.com", model.RoleAdmin)
	const works, ended = "200 and 200", "401 and 303" // an ended session is a visitor on the pages
	check := func(name, token, want string) {
		t.Helper()
		got := fmt.Sprintf("%d and %d", p.send(token, "GET", "/api/v1/me/loans", "").Code, p.open(token, "/account").Code)
		if got != want {
			t.Errorf("%s: the API and the page answer %s, want %s", name, got, want)
		}
	}
	temporary := regexp.MustCompile(`^{"temporary_password":"([A-Z2-7]{12})"}$`)
	reset := func() string {
		t.Helper()
		body := p.send(admin, "POST", fmt.Sprintf("/api/v1/users/%d/reset-password", id), "").Body.String()
		if !temporary.MatchString(body) {
			t.Fatalf("got %s, want only a temporary password: 12 characters of A-Z and 2-7", body)
		}
		return temporary.FindStringSubmatch(body)[1]
	}

	current := password
	for _, step := range []struct {
		name string
		run  func(browser, client string) string // returns the password after the step
	}{
		// First, while every account has the same session version.
		{"a sign-out", func(browser, _ string) string {
			p.submit(browser, "/logout", nil)
			return current
		}},
		{"a change in the API", func(_, client string) string {
			var answer struct{ Token string }
			p.want(200, client, "PUT", "/me/password", passwordChange(current, "second password"), &answer)
			check("the new token", answer.Token, works)
			if got := lifetime(t, answer.Token); got != 24*time.Hour {
				t.Errorf("the new token is valid for %v, want 24 hours", got)
			}
			return "second password"
		}},
		{"a reset by an administrator", func(_, _ string) string {
			first, second := reset(), reset()
			if first == second {
				t.Errorf("two resets give the same password %s: everybody who had one knows the next one", first)
			}
			return second
		}},
		{"a change of the temporary password on the page", func(browser, _ string) string {
			token := session(t, p.submit(browser, "/account", passwordForm(current, "third password", "third password")), "/account?changed")
			check("the new session", token, works)
			page := p.open(token, "/account?changed").Body.String()
			if !strings.Contains(page, "Your password has changed. All other sign-ins of this account have ended.") || strings.Contains(page, `action="/account"`) {
				t.Errorf("the page must say that the password has changed, without a form: %s", page)
			}
			return "third password"
		}},
	} {
		browser := session(t, p.submit("", "/login", loginForm("ann@example.com", current, "")), "/books")
		var client struct{ Token string }
		p.want(200, "", "POST", "/auth/login", credentials("ann@example.com", current), &client)

		next := step.run(browser, client.Token)

		check("the browser after "+step.name, browser, ended)
		check("the API client after "+step.name, client.Token, ended)
		check("another account after "+step.name, admin, works)
		if next != current {
			p.want(401, "", "POST", "/auth/login", credentials("ann@example.com", current), nil) // the old password
			if res := p.submit("", "/login", loginForm("ann@example.com", current, "")); res.Code != http.StatusUnauthorized {
				t.Errorf("the old password after %s: the form answers %d, want 401", step.name, res.Code)
			}
		}
		current = next
	}
}

// Without this rule somebody with an old copy of a session could sign the user out again and
// again.
func TestAnEndedSessionCannotEndANewOne(t *testing.T) {
	p := newProduct(t)
	_, old := p.account("ann@example.com", model.RoleReader)
	p.submit(old, "/logout", nil)
	current := session(t, p.submit("", "/login", loginForm("ann@example.com", password, "")), "/books")

	res := p.submit(old, "/logout", nil)

	if res.Code != http.StatusSeeOther || res.Header().Get("Location") != "/books" {
		t.Errorf("sign out with the old session: got %d to %q, want 303 to /books as always", res.Code, res.Header().Get("Location"))
	}
	p.want(200, current, "GET", "/me/loans", "", nil)
}

// A stranger at an open browser must not take the account over. So a change needs the current
// password, and guesses at it count with the failed sign-ins. A wrong one is no 401: the
// client would think that its token does not work any more.
func TestPasswordChangeNeedsTheCurrentPassword(t *testing.T) {
	p := newProduct(t)
	_, ann := p.account("ann@example.com", model.RoleReader)
	const wrong, next = "wrong password", "another password"
	tooLong := strings.Repeat("x", 73)
	for _, tt := range []struct{ current, next, repeated, message string }{
		{password, next, "other password", "The passwords do not match."},
		{wrong, "short-1", "short-1", "Use a password of at least 8 characters."},
		{wrong, tooLong, tooLong, "This password is too long. Use at most 72 bytes; a letter outside the English alphabet takes 2 to 4."},
		{wrong, next, next, "The current password is not correct."},
	} {
		res := p.submit(ann, "/account", passwordForm(tt.current, tt.next, tt.repeated))
		body := res.Body.String()
		if res.Code != http.StatusUnprocessableEntity || !strings.Contains(body, ">"+tt.message) || len(res.Result().Cookies()) != 0 {
			t.Errorf("the page: got %d, want 422 with %q and the same session: %s", res.Code, tt.message, body)
		}
		if strings.Contains(body, tt.current) || strings.Contains(body, tt.next) || strings.Contains(body, tt.repeated) {
			t.Errorf("%s The page must not repeat a typed password: %s", tt.message, body)
		}
		if tt.next == tt.repeated { // the API takes the new password only once
			text := strings.ToLower(strings.TrimSuffix(tt.message, "."))
			p.refuses(ann, 422, "validation_error", request{"PUT", "/me/password", passwordChange(tt.current, tt.next), text})
		}
	}

	// Only the last case counts: 2 wrong passwords. The server checks the length first.
	for range auth.SignInFailuresPerAccount - 2 {
		p.want(401, "", "POST", "/auth/login", credentials("ann@example.com", wrong), nil)
	}
	for name, res := range map[string]*httptest.ResponseRecorder{
		"the page":         p.submit(ann, "/account", passwordForm(password, next, next)),
		"the API":          p.send(ann, "PUT", "/api/v1/me/password", passwordChange(password, next)),
		"the sign-in form": p.submit("", "/login", loginForm("ann@example.com", password, "")),
	} {
		if res.Code != http.StatusTooManyRequests || res.Header().Get("Retry-After") == "" || !strings.Contains(res.Body.String(), "oo many sign-in attempts from your network. Try again in 15 min") {
			t.Errorf("%s with the right password: got %d, Retry-After %q, want 429 after %d wrong ones: %s",
				name, res.Code, res.Header().Get("Retry-After"), auth.SignInFailuresPerAccount, res.Body.String())
		}
	}

	// Nothing has changed: the session goes on, and the password works from another network.
	p.want(200, ann, "GET", "/me/loans", "", nil)
	elsewhere := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(credentials("ann@example.com", password)))
	elsewhere.RemoteAddr = "198.51.100.7:4000"
	if res := p.browse("", elsewhere); res.Code != http.StatusOK {
		t.Errorf("the password after the refused changes: got %d %s, want 200", res.Code, res.Body.String())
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
			return p.send("", "POST", "/api/v1/auth/register", credentials(email, password))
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
	for _, path := range []string{"/login", "/register", "/account", "/books", "/books/1", "/authors/1"} {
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
