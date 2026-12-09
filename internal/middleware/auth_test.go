package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"libratrack/internal/auth"
	"libratrack/internal/middleware"
)

func TestAuthMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("JWT_SECRET", "middleware-test-secret-0123456789abcdef")

	valid, err := auth.GenerateToken(42, "librarian", time.Hour)
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	expired, err := auth.GenerateToken(42, "librarian", time.Nanosecond)
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	time.Sleep(time.Millisecond)

	tests := []struct {
		name   string
		header string
		want   int
	}{
		{name: "no header", header: "", want: http.StatusUnauthorized},
		{name: "other scheme", header: "Basic " + valid, want: http.StatusUnauthorized},
		{name: "scheme without token", header: "Bearer ", want: http.StatusUnauthorized},
		{name: "token without scheme", header: valid, want: http.StatusUnauthorized},
		{name: "tampered token", header: "Bearer " + valid[:len(valid)-2] + "xx", want: http.StatusUnauthorized},
		{name: "expired token", header: "Bearer " + expired, want: http.StatusUnauthorized},
		{name: "valid token", header: "Bearer " + valid, want: http.StatusOK},
		{name: "scheme is case-insensitive", header: "bearer " + valid, want: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := gin.New()
			router.GET("/me", middleware.AuthMiddleware(), func(c *gin.Context) {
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
			if tt.want == http.StatusOK && body != `{"role":"librarian","user_id":42}` {
				t.Fatalf("the context must carry the token claims, got %s", body)
			}
			if tt.want == http.StatusUnauthorized && !strings.Contains(body, `"code":"unauthorized"`) {
				t.Fatalf("expected the error envelope, got %s", body)
			}
		})
	}
}
