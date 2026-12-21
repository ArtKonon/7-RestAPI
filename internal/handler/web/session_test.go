package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"libratrack/internal/auth"
	"libratrack/internal/model"
	"libratrack/internal/ratelimit"
	"libratrack/internal/repository"
)

const testJWTSecret = "web-session-test-secret-0123456789abcdef"

// fakeAccounts is an in-memory Accounts store.
type fakeAccounts struct {
	mu    sync.Mutex
	users map[int]model.User
}

func (f *fakeAccounts) GetByEmail(_ context.Context, email string) (model.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, user := range f.users {
		if user.Email == email {
			return user, nil
		}
	}
	return model.User{}, repository.ErrNotFound
}

func (f *fakeAccounts) GetByID(_ context.Context, id int) (model.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	user, ok := f.users[id]
	if !ok {
		return model.User{}, repository.ErrNotFound
	}
	return user, nil
}

// Create stores user with the next free id, like the users table with its unique email.
func (f *fakeAccounts) Create(_ context.Context, user *model.User) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	nextID := 1
	for id, existing := range f.users {
		if existing.Email == user.Email {
			return repository.ErrConflict
		}
		nextID = max(nextID, id+1)
	}
	user.ID = nextID
	f.users[user.ID] = *user
	return nil
}

func (f *fakeAccounts) setRole(id int, role string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	user := f.users[id]
	user.Role = role
	f.users[id] = user
}

const (
	librarianID = 1
	readerID    = 2
	password    = "correct horse battery"
)

func newAccounts(t *testing.T) *fakeAccounts {
	t.Helper()
	t.Setenv("JWT_SECRET", testJWTSecret)
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	return &fakeAccounts{users: map[int]model.User{
		librarianID: {ID: librarianID, Email: "librarian@example.com", PasswordHash: hash, Role: model.RoleLibrarian},
		readerID:    {ID: readerID, Email: "reader@example.com", PasswordHash: hash, Role: model.RoleReader},
	}}
}

// signIn posts the sign-in form and returns the session cookie.
func signIn(t *testing.T, h *Handler, email string) *http.Cookie {
	t.Helper()
	res := httptest.NewRecorder()
	h.Login(res, postForm("/login", url.Values{"email": {email}, "password": {password}}))
	if res.Code != http.StatusSeeOther {
		t.Fatalf("sign-in of %s: status %d, body %s", email, res.Code, res.Body.String())
	}
	for _, cookie := range res.Result().Cookies() {
		if cookie.Name == sessionCookieName {
			return cookie
		}
	}
	t.Fatalf("sign-in of %s set no session cookie", email)
	return nil
}

func withCookie(req *http.Request, cookie *http.Cookie) *http.Request {
	if cookie != nil {
		req.AddCookie(cookie)
	}
	return req
}

func TestLoginStartsSessionAndRedirects(t *testing.T) {
	h := NewHandler(repository.NewInMemoryBookRepository(), WithAccounts(newAccounts(t)), WithEditorsOnly(true))
	res := httptest.NewRecorder()
	form := url.Values{"email": {"  Librarian@Example.com "}, "password": {password}, "next": {"/books/new"}}

	h.Login(res, postForm("/login", form))

	if res.Code != http.StatusSeeOther || res.Header().Get("Location") != "/books/new" {
		t.Fatalf("got %d to %q, want 303 to /books/new", res.Code, res.Header().Get("Location"))
	}
	cookies := res.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != sessionCookieName {
		t.Fatalf("want one session cookie, got %+v", cookies)
	}
	cookie := cookies[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.MaxAge != int(sessionTTL.Seconds()) {
		t.Fatalf("session cookie must be HttpOnly, SameSite=Lax and expire with the session: %+v", cookie)
	}

	page := httptest.NewRecorder()
	h.ListBooksPage(page, withCookie(httptest.NewRequest(http.MethodGet, "/books", nil), cookie))
	body := page.Body.String()
	if !strings.Contains(body, "librarian@example.com (librarian)") || !strings.Contains(body, `action="/logout"`) {
		t.Fatalf("expected the signed-in user and a sign-out button, got: %s", body)
	}
}

func TestLoginRejectsBadCredentialsTheSameWay(t *testing.T) {
	h := NewHandler(repository.NewInMemoryBookRepository(), WithAccounts(newAccounts(t)))
	tests := []struct {
		name     string
		email    string
		password string
	}{
		{name: "unknown email", email: "nobody@example.com", password: password},
		{name: "wrong password", email: "librarian@example.com", password: "wrong password"},
		{name: "malformed email", email: "not-an-email", password: password},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := httptest.NewRecorder()
			h.Login(res, postForm("/login", url.Values{"email": {tt.email}, "password": {tt.password}}))

			if res.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", res.Code)
			}
			if len(res.Result().Cookies()) != 0 {
				t.Fatal("a failed sign-in must not set a cookie")
			}
			body := res.Body.String()
			if !strings.Contains(body, "Invalid email or password.") {
				t.Fatalf("expected the generic error, got: %s", body)
			}
			if !strings.Contains(body, `value="`+tt.email+`"`) || strings.Contains(body, tt.password) {
				t.Fatalf("the form must keep the email and drop the password, got: %s", body)
			}
		})
	}
}

func TestLoginIsThrottledAfterRepeatedFailures(t *testing.T) {
	h := NewHandler(repository.NewInMemoryBookRepository(), WithAccounts(newAccounts(t)), WithLoginLimiter(ratelimit.NewLoginLimiter()))
	attempt := func(pass string) *httptest.ResponseRecorder {
		res := httptest.NewRecorder()
		h.Login(res, postForm("/login", url.Values{"email": {"librarian@example.com"}, "password": {pass}}))
		return res
	}

	for i := 1; i <= ratelimit.LoginFailuresPerAccount; i++ {
		if res := attempt("wrong password"); res.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d: status %d, want 401", i, res.Code)
		}
	}
	res := attempt(password)
	if res.Code != http.StatusTooManyRequests || res.Header().Get("Retry-After") == "" {
		t.Fatalf("status %d, Retry-After %q; want 429 with Retry-After", res.Code, res.Header().Get("Retry-After"))
	}
	if !strings.Contains(res.Body.String(), "Too many sign-in attempts from your network.") || len(res.Result().Cookies()) != 0 {
		t.Fatalf("expected the throttling message and no session, got: %s", res.Body.String())
	}
}

func TestLoginLimitHoldsForParallelGuesses(t *testing.T) {
	h := NewHandler(repository.NewInMemoryBookRepository(), WithAccounts(newAccounts(t)), WithLoginLimiter(ratelimit.NewLoginLimiter()))
	const guesses = 20
	start := make(chan struct{})
	codes := make(chan int, guesses)
	for i := 0; i < guesses; i++ {
		go func() {
			<-start
			res := httptest.NewRecorder()
			h.Login(res, postForm("/login", url.Values{"email": {"librarian@example.com"}, "password": {"wrong password"}}))
			codes <- res.Code
		}()
	}
	close(start)

	checked := 0
	for i := 0; i < guesses; i++ {
		if code := <-codes; code == http.StatusUnauthorized {
			checked++
		} else if code != http.StatusTooManyRequests {
			t.Fatalf("status %d, want 401 or 429", code)
		}
	}
	if checked != ratelimit.LoginFailuresPerAccount {
		t.Fatalf("%d passwords were checked, want %d", checked, ratelimit.LoginFailuresPerAccount)
	}
}

// Without a limit net/http reads a form of up to 10 MB into memory for every request.
func TestFormsAreLimitedInSize(t *testing.T) {
	h := NewHandler(repository.NewInMemoryBookRepository(), WithAccounts(newAccounts(t)))
	handlers := map[string]http.HandlerFunc{
		"/login": h.Login, "/register": h.Register, "/books": h.CreateBook, "/books/1": h.UpdateBook, "/authors/1": h.UpdateAuthor,
	}
	for target, handle := range handlers {
		t.Run(target, func(t *testing.T) {
			req := postForm(target, url.Values{"email": {strings.Repeat("a", 2<<20)}, "password": {password}})
			req.SetPathValue("id", "1")
			res := httptest.NewRecorder()

			handle(res, req)

			if res.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("status %d, want 413", res.Code)
			}
		})
	}
}

func TestLoginWithoutAccountsIsNotAvailable(t *testing.T) {
	h := NewHandler(repository.NewInMemoryBookRepository())

	res := httptest.NewRecorder()
	h.Login(res, postForm("/login", url.Values{"email": {"a@example.com"}, "password": {password}}))
	if res.Code != http.StatusNotFound {
		t.Fatalf("POST /login without accounts: status %d, want 404", res.Code)
	}

	page := httptest.NewRecorder()
	h.LoginPage(page, httptest.NewRequest(http.MethodGet, "/login", nil))
	if !strings.Contains(page.Body.String(), "Sign-in is not available") {
		t.Fatalf("expected an explanation on the sign-in page, got: %s", page.Body.String())
	}
}

func TestLogoutClearsSession(t *testing.T) {
	h := NewHandler(repository.NewInMemoryBookRepository(), WithAccounts(newAccounts(t)))
	res := httptest.NewRecorder()

	h.Logout(res, httptest.NewRequest(http.MethodPost, "/logout", nil))

	if res.Code != http.StatusSeeOther || res.Header().Get("Location") != defaultNext {
		t.Fatalf("got %d to %q, want 303 to %s", res.Code, res.Header().Get("Location"), defaultNext)
	}
	cookies := res.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != sessionCookieName || cookies[0].MaxAge >= 0 {
		t.Fatalf("expected the session cookie to be deleted, got %+v", cookies)
	}
}

func TestSafeNextAcceptsOnlyLocalPaths(t *testing.T) {
	tests := map[string]string{
		"/books/new":              "/books/new",
		"/books?q=go":             "/books?q=go",
		"":                        "",
		"books":                   "",
		"//evil.example":          "",
		`/\evil.example`:          "",
		`/./\evil.example`:        "",
		`/a/../\evil.example`:     "",
		`/books\..\evil.example`:  "",
		"https://evil.example/":   "",
		"javascript:alert(1)":     "",
		"/%zz":                    "",
		"/authors/Jane%20Austen/": "/authors/Jane%20Austen/",
	}
	for raw, want := range tests {
		if got := safeNext(raw); got != want {
			t.Errorf("safeNext(%q) = %q, want %q", raw, got, want)
		}
	}
}

// http.Redirect cleans the path ("/./x" becomes "/x"), and browsers read "/\" as "//".
// So the Location header is checked here, not only the result of safeNext.
func TestSignInNeverRedirectsToAnotherSite(t *testing.T) {
	h := NewHandler(repository.NewInMemoryBookRepository(), WithAccounts(newAccounts(t)))
	for i, next := range []string{`/./\evil.example`, `/a/../\evil.example`, "//evil.example", "https://evil.example"} {
		login := httptest.NewRecorder()
		h.Login(login, postForm("/login", url.Values{"email": {"reader@example.com"}, "password": {password}, "next": {next}}))
		register := httptest.NewRecorder()
		email := "new" + strconv.Itoa(i) + "@example.com"
		h.Register(register, postForm("/register", registrationForm(email, "new-password-1", "new-password-1", next)))

		for name, res := range map[string]*httptest.ResponseRecorder{"login": login, "register": register} {
			if res.Code != http.StatusSeeOther || res.Header().Get("Location") != defaultNext {
				t.Errorf("%s with next=%q: got %d to %q, want 303 to %s", name, next, res.Code, res.Header().Get("Location"), defaultNext)
			}
		}
	}
}

func TestRequireEditor(t *testing.T) {
	accounts := newAccounts(t)
	protected := NewHandler(repository.NewInMemoryBookRepository(), WithAccounts(accounts), WithEditorsOnly(true))
	open := NewHandler(repository.NewInMemoryBookRepository(), WithAccounts(accounts))
	librarian := signIn(t, protected, "librarian@example.com")
	reader := signIn(t, protected, "reader@example.com")

	t.Setenv("JWT_SECRET", "another-secret-0123456789abcdef0123456789")
	forged := signIn(t, protected, "librarian@example.com")
	t.Setenv("JWT_SECRET", testJWTSecret)

	htmxDelete := httptest.NewRequest(http.MethodDelete, "/books/1", nil)
	htmxDelete.Header.Set("HX-Request", "true")

	tests := []struct {
		name         string
		handler      *Handler
		req          *http.Request
		cookie       *http.Cookie
		wantStatus   int
		wantLocation string
		wantHeader   string
	}{
		{name: "anonymous GET goes to sign-in and back", handler: protected, req: httptest.NewRequest(http.MethodGet, "/books/new", nil),
			wantStatus: http.StatusSeeOther, wantLocation: "/login?next=%2Fbooks%2Fnew"},
		{name: "anonymous POST goes to sign-in", handler: protected, req: postForm("/books", url.Values{}),
			wantStatus: http.StatusSeeOther, wantLocation: "/login"},
		{name: "anonymous htmx request gets HX-Redirect", handler: protected, req: htmxDelete,
			wantStatus: http.StatusUnauthorized, wantHeader: "/login"},
		{name: "forged session counts as anonymous", handler: protected, req: postForm("/books", url.Values{}), cookie: forged,
			wantStatus: http.StatusSeeOther, wantLocation: "/login"},
		{name: "reader is forbidden", handler: protected, req: postForm("/books", url.Values{}), cookie: reader,
			wantStatus: http.StatusForbidden},
		{name: "librarian passes", handler: protected, req: postForm("/books", url.Values{}), cookie: librarian,
			wantStatus: http.StatusTeapot},
		{name: "open catalog lets anyone pass", handler: open, req: postForm("/books", url.Values{}),
			wantStatus: http.StatusTeapot},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			next := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }
			res := httptest.NewRecorder()

			tt.handler.RequireEditor(next)(res, withCookie(tt.req, tt.cookie))

			if res.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", res.Code, tt.wantStatus)
			}
			if got := res.Header().Get("Location"); got != tt.wantLocation {
				t.Fatalf("Location = %q, want %q", got, tt.wantLocation)
			}
			if got := res.Header().Get("HX-Redirect"); got != tt.wantHeader {
				t.Fatalf("HX-Redirect = %q, want %q", got, tt.wantHeader)
			}
		})
	}
}

func TestRoleIsReadOnEveryRequest(t *testing.T) {
	accounts := newAccounts(t)
	h := NewHandler(repository.NewInMemoryBookRepository(), WithAccounts(accounts), WithEditorsOnly(true))
	cookie := signIn(t, h, "librarian@example.com")
	next := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }

	accounts.setRole(librarianID, model.RoleReader)

	res := httptest.NewRecorder()
	h.RequireEditor(next)(res, withCookie(postForm("/books", url.Values{}), cookie))
	if res.Code != http.StatusForbidden {
		t.Fatalf("a demoted librarian must lose access at once: status %d, want 403", res.Code)
	}
}

func TestBooksPageShowsEditActionsOnlyToEditors(t *testing.T) {
	accounts := newAccounts(t)
	repo := repository.NewInMemoryBookRepository()
	mustCreate(t, repo, model.Book{Title: "Go", ISBN: "1", Category: model.Category{Name: "Programming"}, Authors: []model.Author{{FullName: "Alan Donovan"}}})
	h := NewHandler(repo, WithAccounts(accounts), WithEditorsOnly(true))
	librarian := signIn(t, h, "librarian@example.com")
	reader := signIn(t, h, "reader@example.com")

	tests := []struct {
		name     string
		cookie   *http.Cookie
		canEdit  bool
		wantText string
	}{
		{name: "anonymous", cookie: nil, canEdit: false, wantText: `href="/login"`},
		{name: "reader", cookie: reader, canEdit: false, wantText: "reader@example.com (reader)"},
		{name: "librarian", cookie: librarian, canEdit: true, wantText: "librarian@example.com (librarian)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := httptest.NewRecorder()
			h.ListBooksPage(res, withCookie(httptest.NewRequest(http.MethodGet, "/books", nil), tt.cookie))
			body := res.Body.String()

			if !strings.Contains(body, tt.wantText) {
				t.Fatalf("expected %s in the page, got: %s", tt.wantText, body)
			}
			for _, action := range []string{`href="/books/new"`, "hx-delete=", `/edit"`} {
				if strings.Contains(body, action) != tt.canEdit {
					t.Fatalf("action %s shown = %v, want %v", action, !tt.canEdit, tt.canEdit)
				}
			}
		})
	}
}
