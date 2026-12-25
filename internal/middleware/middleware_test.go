package middleware

import (
	"bytes"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"libratrack/internal/apierror"
)

// requestLog returns what Logger writes for a GET request to target.
func requestLog(t *testing.T, target string) string {
	t.Helper()
	gin.SetMode(gin.TestMode)
	var out bytes.Buffer
	previous := gin.DefaultWriter
	gin.DefaultWriter = &out
	t.Cleanup(func() { gin.DefaultWriter = previous })
	router := gin.New()
	router.Use(Logger())
	for _, path := range []string{"/loans", "/clock"} {
		router.GET(path, func(c *gin.Context) { c.Status(http.StatusOK) })
	}
	router.GET("/failure", func(c *gin.Context) { apierror.Internal(c, errors.New("the disk is full")) })
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, target, nil))
	return out.String()
}

// Queries hold personal data: the loan list filters by the email of a reader.
func TestLoggerOmitsTheQueryString(t *testing.T) {
	out := requestLog(t, "/loans?user_email=reader@example.com")
	if !strings.Contains(out, "GET /loans ") || !strings.Contains(out, " 200 ") {
		t.Fatalf("the log must name the request and its status, got %q", out)
	}
	if strings.Contains(out, "reader@example.com") {
		t.Fatalf("the log must not contain the query string, got %q", out)
	}
}

// A line break in the address must not start a line that looks like another request.
func TestLoggerWritesOneLineForEveryAddress(t *testing.T) {
	out := requestLog(t, "/x%0A203.0.113.9%20-%20forged%0D%1B[31m")
	if strings.Count(out, "\n") != 1 || !strings.HasSuffix(out, "\n") || strings.ContainsAny(out, "\r\x1b") {
		t.Fatalf("want one line without control characters, got %q", out)
	}
	if !strings.Contains(out, "GET /x%0A203.0.113.9%20-%20forged%0D%1B") {
		t.Fatalf("the log must show the address as it was sent, got %q", out)
	}
}

// Every open start page asks for the clock 1800 times an hour.
func TestLoggerSkipsTheClock(t *testing.T) {
	if out := requestLog(t, "/clock"); out != "" {
		t.Fatalf("the clock must not fill the log, got %q", out)
	}
}

// The client of a failed request gets a general text, so only the log says why it failed.
func TestLoggerShowsWhyARequestFailed(t *testing.T) {
	if out := requestLog(t, "/failure"); !strings.Contains(out, " 500 ") || !strings.Contains(out, "the disk is full") {
		t.Fatalf("the log must have the status and the error, got %q", out)
	}
}

// Gin has a panic log of its own. In debug mode it holds the request with its cookies,
// so a session could be read from the log.
func TestRecoveryLogsAPanicOnceAndWithoutTheRequest(t *testing.T) {
	gin.SetMode(gin.DebugMode)
	var out bytes.Buffer
	previousGin, previousDebug, previousLog := gin.DefaultErrorWriter, gin.DefaultWriter, log.Writer()
	gin.DefaultErrorWriter, gin.DefaultWriter = &out, io.Discard
	log.SetOutput(&out)
	t.Cleanup(func() {
		gin.SetMode(gin.TestMode)
		gin.DefaultErrorWriter, gin.DefaultWriter = previousGin, previousDebug
		log.SetOutput(previousLog)
	})
	router := gin.New()
	router.Use(Recovery())
	router.GET("/", func(*gin.Context) { panic("boom at the desk") })
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Cookie", "libratrack_session=secret-token")
	res := httptest.NewRecorder()

	router.ServeHTTP(res, req)

	if res.Code != http.StatusInternalServerError || strings.Contains(res.Body.String(), "boom") {
		t.Fatalf("got %d %s, want a 500 without details", res.Code, res.Body.String())
	}
	if got := strings.Count(out.String(), "boom at the desk"); got != 1 {
		t.Errorf("the panic is in the log %d times, want 1", got)
	}
	if strings.Contains(out.String(), "secret-token") {
		t.Error("the session cookie is in the log")
	}
}
