package middleware_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"libratrack/internal/auth"
	"libratrack/internal/middleware"
	"libratrack/internal/model"
	"libratrack/internal/repository"
)

// accounts is an in-memory middleware.UserLoader; err, if set, is returned instead.
type accounts struct {
	users map[int]model.User
	err   error
}

func (a accounts) GetByID(_ context.Context, id int) (model.User, error) {
	if a.err != nil {
		return model.User{}, a.err
	}
	user, ok := a.users[id]
	if !ok {
		return model.User{}, repository.ErrNotFound
	}
	return user, nil
}

func TestAuthMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("JWT_SECRET", "middleware-test-secret-0123456789abcdef")

	token := func(userID int, role string, ttl time.Duration) string {
		t.Helper()
		value, err := auth.GenerateToken(userID, role, ttl)
		if err != nil {
			t.Fatalf("generate token: %v", err)
		}
		return value
	}
	valid := token(42, "librarian", time.Hour)
	expired := token(42, "librarian", time.Nanosecond)
	// The token still says admin, but an admin has made the account a reader since.
	demoted := token(7, "admin", time.Hour)
	removed := token(99, "librarian", time.Hour)
	time.Sleep(time.Millisecond)

	store := accounts{users: map[int]model.User{
		42: {ID: 42, Email: "ann@example.com", Role: model.RoleLibrarian},
		7:  {ID: 7, Email: "bob@example.com", Role: model.RoleReader},
	}}
	tests := []struct {
		name   string
		header string
		store  accounts
		want   int
		body   string
	}{
		{name: "no header", header: "", want: http.StatusUnauthorized},
		{name: "other scheme", header: "Basic " + valid, want: http.StatusUnauthorized},
		{name: "scheme without token", header: "Bearer ", want: http.StatusUnauthorized},
		{name: "token without scheme", header: valid, want: http.StatusUnauthorized},
		{name: "tampered token", header: "Bearer " + valid[:len(valid)-2] + "xx", want: http.StatusUnauthorized},
		{name: "expired token", header: "Bearer " + expired, want: http.StatusUnauthorized},
		{name: "valid token", header: "Bearer " + valid, want: http.StatusOK, body: `{"role":"librarian","user_id":42}`},
		{name: "scheme is case-insensitive", header: "bearer " + valid, want: http.StatusOK, body: `{"role":"librarian","user_id":42}`},
		{name: "role comes from the database", header: "Bearer " + demoted, want: http.StatusOK, body: `{"role":"reader","user_id":7}`},
		{name: "removed account", header: "Bearer " + removed, want: http.StatusUnauthorized},
		{name: "database failure", header: "Bearer " + valid, store: accounts{err: errors.New("connection refused")}, want: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			users := store
			if tt.store.err != nil {
				users = tt.store
			}
			router := gin.New()
			router.GET("/me", middleware.AuthMiddleware(users), func(c *gin.Context) {
				c.JSON(http.StatusOK, gin.H{"user_id": c.GetInt(middleware.ContextUserID), "role": c.GetString(middleware.ContextRole)})
			})
			req := httptest.NewRequest(http.MethodGet, "/me", nil)
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}
			res := httptest.NewRecorder()

			router.ServeHTTP(res, req)

			if res.Code != tt.want {
				t.Fatalf("status = %d, want %d; body %s", res.Code, tt.want, res.Body.String())
			}
			body := res.Body.String()
			if tt.body != "" && body != tt.body {
				t.Fatalf("the context must carry the stored account, got %s, want %s", body, tt.body)
			}
			if tt.want != http.StatusOK && !strings.Contains(body, `"error":{"code"`) {
				t.Fatalf("expected the error envelope, got %s", body)
			}
			if strings.Contains(body, "connection refused") {
				t.Fatalf("the database error must not reach the client, got %s", body)
			}
		})
	}
}
