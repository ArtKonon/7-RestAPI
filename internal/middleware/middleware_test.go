package middleware

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// Queries hold personal data: the loan list filters by the email of a reader.
func TestLoggerOmitsTheQueryString(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var out bytes.Buffer
	previous := gin.DefaultWriter
	gin.DefaultWriter = &out
	t.Cleanup(func() { gin.DefaultWriter = previous })
	router := gin.New()
	router.Use(Logger())
	router.GET("/loans", func(c *gin.Context) { c.Status(http.StatusOK) })

	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/loans?user_email=reader@example.com", nil))

	if !strings.Contains(out.String(), "GET /loans ") || !strings.Contains(out.String(), " 200 ") {
		t.Fatalf("the log must name the request and its status, got %q", out.String())
	}
	if strings.Contains(out.String(), "reader@example.com") {
		t.Fatalf("the log must not contain the query string, got %q", out.String())
	}
}
