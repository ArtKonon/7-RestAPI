package middleware_test

import (
	"fmt"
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
	"libratrack/internal/testdb"
)

func TestAuthMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("JWT_SECRET", "middleware-test-secret-0123456789abcdef")
	db := testdb.Schema(t)
	store := repository.NewStore(db)
	account := func(email, role string) int {
		t.Helper()
		user, err := store.CreateUser(t.Context(), model.User{Email: email, Role: role})
		if err != nil {
			t.Fatalf("create %s: %v", email, err)
		}
		return user.ID
	}
	token := func(userID int, role string, ttl time.Duration) string {
		t.Helper()
		value, err := auth.GenerateToken(userID, role, ttl)
		if err != nil {
			t.Fatalf("generate token: %v", err)
		}
		return value
	}
	ann, bob := account("ann@example.com", model.RoleLibrarian), account("bob@example.com", model.RoleReader)
	valid := token(ann, "librarian", time.Hour)
	expired := token(ann, "librarian", time.Nanosecond)
	// The token still says admin, but an admin has made the account a reader since.
	demoted := token(bob, "admin", time.Hour)
	removed := token(bob+1000, "librarian", time.Hour)
	time.Sleep(time.Millisecond)

	router := gin.New()
	router.GET("/me", middleware.AuthMiddleware(store), func(c *gin.Context) {
		c.String(http.StatusOK, "%d %s", c.GetInt(middleware.ContextUserID), c.GetString(middleware.ContextRole))
	})
	send := func(header string) (int, string) {
		req := httptest.NewRequest(http.MethodGet, "/me", nil)
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res.Code, res.Body.String()
	}

	librarian := fmt.Sprintf("%d librarian", ann)
	tests := []struct {
		name   string
		header string
		want   string // the account in the context, or "" for a refused request
	}{
		{name: "no header", header: ""},
		{name: "other scheme", header: "Basic " + valid},
		{name: "scheme without token", header: "Bearer "},
		{name: "token without scheme", header: valid},
		{name: "tampered token", header: "Bearer " + valid[:len(valid)-2] + "xx"},
		{name: "expired token", header: "Bearer " + expired},
		{name: "removed account", header: "Bearer " + removed},
		{name: "valid token", header: "Bearer " + valid, want: librarian},
		{name: "scheme is case-insensitive", header: "bearer " + valid, want: librarian},
		{name: "role comes from the database", header: "Bearer " + demoted, want: fmt.Sprintf("%d reader", bob)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, body := send(tt.header)
			if tt.want != "" && (code != http.StatusOK || body != tt.want) {
				t.Fatalf("got %d %s, want 200 and the stored account %q", code, body, tt.want)
			}
			if tt.want == "" && (code != http.StatusUnauthorized || !strings.Contains(body, `"error":{"code":"unauthorized"`)) {
				t.Fatalf("got %d %s, want 401 with the error envelope", code, body)
			}
		})
	}

	if err := db.Exec("DROP TABLE users CASCADE").Error; err != nil {
		t.Fatalf("break the database: %v", err)
	}
	code, body := send("Bearer " + valid)
	if code != http.StatusInternalServerError || body != `{"error":{"code":"internal_server_error","message":"internal server error"}}` {
		t.Fatalf("database failure: got %d %s, want 500 without details", code, body)
	}
}
