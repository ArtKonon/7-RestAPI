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
	db := testdb.Schema(t)
	store := repository.NewStore(db)
	service := auth.NewService(store, "middleware-test-secret-0123456789abcdef")
	account := func(email, role string) model.User {
		t.Helper()
		user, err := store.CreateUser(t.Context(), model.User{Email: email, Role: role})
		if err != nil {
			t.Fatalf("create %s: %v", email, err)
		}
		return user
	}
	token := func(user model.User, ttl time.Duration) string {
		t.Helper()
		value, err := service.Token(user, ttl)
		if err != nil {
			t.Fatalf("make a token: %v", err)
		}
		return value
	}
	ann, bob := account("ann@example.com", model.RoleLibrarian), account("bob@example.com", model.RoleLibrarian)
	valid := token(ann, time.Hour)
	expired := token(ann, -time.Minute)
	removed := token(model.User{ID: bob.ID + 1000}, time.Hour)
	demoted := token(bob, time.Hour)
	if err := db.Exec("UPDATE users SET role = 'reader' WHERE id = ?", bob.ID).Error; err != nil {
		t.Fatalf("make bob a reader: %v", err)
	}

	// The user id of ann with the signature of the token of bob.
	tampered := valid[:strings.LastIndex(valid, ".")] + demoted[strings.LastIndex(demoted, "."):]

	router := gin.New()
	router.GET("/me", middleware.AuthMiddleware(service), func(c *gin.Context) {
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

	librarian := fmt.Sprintf("%d librarian", ann.ID)
	tests := []struct {
		name   string
		header string
		want   string // the account in the context, or "" for a refused request
	}{
		{name: "no header", header: ""},
		{name: "other scheme", header: "Basic " + valid},
		{name: "scheme without token", header: "Bearer "},
		{name: "token without scheme", header: valid},
		{name: "tampered token", header: "Bearer " + tampered},
		{name: "expired token", header: "Bearer " + expired},
		{name: "removed account", header: "Bearer " + removed},
		{name: "valid token", header: "Bearer " + valid, want: librarian},
		{name: "scheme is case-insensitive", header: "bearer " + valid, want: librarian},
		{name: "role comes from the database", header: "Bearer " + demoted, want: fmt.Sprintf("%d reader", bob.ID)},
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
