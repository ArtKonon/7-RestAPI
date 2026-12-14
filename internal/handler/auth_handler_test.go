package handler

import (
	"context"
	"net/http"
	"strconv"
	"testing"

	"github.com/gin-gonic/gin"

	"libratrack/internal/auth"
	"libratrack/internal/model"
	"libratrack/internal/ratelimit"
	"libratrack/internal/repository"
)

// fakeUsers is an in-memory repository.UserRepository keyed by email.
type fakeUsers struct {
	users map[string]model.User
}

func (f *fakeUsers) Create(_ context.Context, user *model.User) error {
	if _, taken := f.users[user.Email]; taken {
		return repository.ErrConflict
	}
	user.ID = len(f.users) + 1
	f.users[user.Email] = *user
	return nil
}

func (f *fakeUsers) GetByEmail(_ context.Context, email string) (model.User, error) {
	user, ok := f.users[email]
	if !ok {
		return model.User{}, repository.ErrNotFound
	}
	return user, nil
}

func (f *fakeUsers) GetByID(_ context.Context, id int) (model.User, error) {
	for _, user := range f.users {
		if user.ID == id {
			return user, nil
		}
	}
	return model.User{}, repository.ErrNotFound
}

func (f *fakeUsers) List(context.Context) ([]model.User, error) { return nil, nil }

func (f *fakeUsers) UpdateRole(context.Context, int, string) (model.User, error) {
	return model.User{}, repository.ErrNotFound
}

const testPassword = "correct horse battery"

func loginRouter(t *testing.T) *gin.Engine {
	t.Helper()
	router, _, _ := newAuthRouter(t)
	return router
}

// newAuthRouter serves /login and /register with fresh limiters and two accounts.
func newAuthRouter(t *testing.T) (*gin.Engine, *fakeUsers, *ratelimit.RegistrationLimiter) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	t.Setenv("JWT_SECRET", "handler-test-secret-0123456789abcdef")
	hash, err := auth.HashPassword(testPassword)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	users := &fakeUsers{users: map[string]model.User{
		"ann@example.com": {ID: 1, Email: "ann@example.com", PasswordHash: hash, Role: model.RoleLibrarian},
		"bob@example.com": {ID: 2, Email: "bob@example.com", PasswordHash: hash, Role: model.RoleReader},
	}}
	registrations := ratelimit.NewRegistrationLimiter()
	h := NewAuthHandler(users, ratelimit.NewLoginLimiter(), registrations)
	router := gin.New()
	router.POST("/login", h.Login)
	router.POST("/register", h.Register)
	return router, users, registrations
}

func loginBody(email, password string) string {
	return `{"email":"` + email + `","password":"` + password + `"}`
}

func TestLogin_ThrottlesRepeatedFailures(t *testing.T) {
	router := loginRouter(t)

	for i := 1; i <= ratelimit.LoginFailuresPerAccount; i++ {
		res := serve(t, router, http.MethodPost, "/login", loginBody("ann@example.com", "wrong password"))
		if res.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d: status %d, want 401", i, res.Code)
		}
	}

	// Even the right password is not checked while the client is blocked.
	res := serve(t, router, http.MethodPost, "/login", loginBody("ann@example.com", testPassword))
	if res.Code != http.StatusTooManyRequests || errorCode(t, res) != "too_many_requests" {
		t.Fatalf("status %d, body %s; want 429 too_many_requests", res.Code, res.Body.String())
	}
	if seconds, err := strconv.Atoi(res.Header().Get("Retry-After")); err != nil || seconds <= 0 {
		t.Fatalf("Retry-After = %q, want a positive number of seconds", res.Header().Get("Retry-After"))
	}

	// Another account from the same client is still open (below the per-IP limit).
	if res := serve(t, router, http.MethodPost, "/login", loginBody("bob@example.com", testPassword)); res.Code != http.StatusOK {
		t.Fatalf("other account: status %d, want 200", res.Code)
	}
}

func TestLogin_SuccessResetsTheAccountCounter(t *testing.T) {
	router := loginRouter(t)
	fail := func() int {
		return serve(t, router, http.MethodPost, "/login", loginBody("ann@example.com", "wrong password")).Code
	}

	for i := 1; i < ratelimit.LoginFailuresPerAccount; i++ {
		fail()
	}
	if res := serve(t, router, http.MethodPost, "/login", loginBody("ann@example.com", testPassword)); res.Code != http.StatusOK {
		t.Fatalf("login before the limit: status %d, want 200", res.Code)
	}
	for i := 1; i < ratelimit.LoginFailuresPerAccount; i++ {
		if code := fail(); code != http.StatusUnauthorized {
			t.Fatalf("after a success the count must start again: failure %d got %d", i, code)
		}
	}
}

func TestRegister(t *testing.T) {
	tests := []struct {
		name   string
		body   string
		status int
		code   string
	}{
		{name: "taken email", body: loginBody("Ann@Example.com", "new-password-1"), status: http.StatusUnprocessableEntity, code: "duplicate_email"},
		{name: "malformed email", body: loginBody("not-an-email", "new-password-1"), status: http.StatusUnprocessableEntity, code: "validation_error"},
		{name: "short password", body: loginBody("short@example.com", "1234567"), status: http.StatusUnprocessableEntity, code: "validation_error"},
		{name: "not JSON", body: "email=a@example.com", status: http.StatusUnprocessableEntity, code: "validation_error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := serve(t, loginRouter(t), http.MethodPost, "/register", tt.body)
			if res.Code != tt.status || errorCode(t, res) != tt.code {
				t.Fatalf("status %d, body %s; want %d %s", res.Code, res.Body.String(), tt.status, tt.code)
			}
		})
	}
}

// A client cannot choose its role: the new account is a reader and can sign in at once.
func TestRegister_CreatesReaderThatCanSignIn(t *testing.T) {
	router := loginRouter(t)

	res := serve(t, router, http.MethodPost, "/register",
		`{"email":"  New@Example.com ","password":"new-password-1","role":"admin"}`)

	if res.Code != http.StatusCreated {
		t.Fatalf("status %d, body %s; want 201", res.Code, res.Body.String())
	}
	if want := `{"id":3,"email":"new@example.com","role":"reader"}`; res.Body.String() != want {
		t.Fatalf("body = %s, want %s", res.Body.String(), want)
	}
	if res := serve(t, router, http.MethodPost, "/login", loginBody("new@example.com", "new-password-1")); res.Code != http.StatusOK {
		t.Fatalf("sign-in with the new account: status %d, want 200", res.Code)
	}
}

// httptest requests come from 192.0.2.1.
const testClientIP = "192.0.2.1"

func TestRegister_LimitedPerAddress(t *testing.T) {
	router, users, registrations := newAuthRouter(t)
	for i := 1; i < ratelimit.RegistrationsPerIP; i++ {
		registrations.Attempted(testClientIP)
	}

	// The last allowed registration, then the limit.
	if res := serve(t, router, http.MethodPost, "/register", loginBody("last@example.com", "new-password-1")); res.Code != http.StatusCreated {
		t.Fatalf("last allowed registration: status %d, body %s", res.Code, res.Body.String())
	}
	res := serve(t, router, http.MethodPost, "/register", loginBody("blocked@example.com", "new-password-1"))
	if res.Code != http.StatusTooManyRequests || errorCode(t, res) != "too_many_requests" {
		t.Fatalf("status %d, body %s; want 429 too_many_requests", res.Code, res.Body.String())
	}
	if seconds, err := strconv.Atoi(res.Header().Get("Retry-After")); err != nil || seconds <= 0 {
		t.Fatalf("Retry-After = %q, want a positive number of seconds", res.Header().Get("Retry-After"))
	}
	if _, created := users.users["blocked@example.com"]; created {
		t.Fatal("a blocked registration must not create an account")
	}
}

// A taken email counts (it costs a hash and probes accounts); rejected input does not,
// so a visitor can correct a typo.
func TestRegister_LimitCountsTakenEmailsButNotTypos(t *testing.T) {
	router, _, registrations := newAuthRouter(t)
	for i := 1; i < ratelimit.RegistrationsPerIP; i++ {
		registrations.Attempted(testClientIP)
	}

	for _, body := range []string{loginBody("not-an-email", "new-password-1"), loginBody("typo@example.com", "short")} {
		if res := serve(t, router, http.MethodPost, "/register", body); res.Code != http.StatusUnprocessableEntity {
			t.Fatalf("invalid input: status %d, want 422", res.Code)
		}
	}
	if res := serve(t, router, http.MethodPost, "/register", loginBody("ann@example.com", "new-password-1")); errorCode(t, res) != "duplicate_email" {
		t.Fatalf("taken email: status %d, body %s", res.Code, res.Body.String())
	}
	if res := serve(t, router, http.MethodPost, "/register", loginBody("new@example.com", "new-password-1")); res.Code != http.StatusTooManyRequests {
		t.Fatalf("after the taken email the limit must be reached: status %d", res.Code)
	}
}
