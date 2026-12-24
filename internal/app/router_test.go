package app_test

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"gorm.io/gorm"

	"libratrack/internal/app"
	"libratrack/internal/middleware"
)

// NewRouterWithDB registers every route once; gin panics on a duplicate route.
// It only stores the *gorm.DB, so a zero value is enough here.
func TestNewRouterWithDB_RegistersRoutesOnce(t *testing.T) {
	defer func() {
		if rec := recover(); rec != nil {
			t.Fatalf("NewRouterWithDB panicked while registering routes: %v", rec)
		}
	}()

	_ = app.NewRouterWithDB(&gorm.DB{})
	_ = app.NewRouterWithDB(&gorm.DB{}, app.WithAuthForWrites(true))
}

func TestRouterBasics(t *testing.T) {
	router := app.NewRouter()
	tests := []struct {
		name        string
		method      string
		path        string
		status      int
		contentType string
		contains    string
	}{
		{name: "health", method: http.MethodGet, path: "/health", status: http.StatusOK, contentType: "application/json", contains: `"status":"ok"`},
		{name: "unknown route is JSON", method: http.MethodGet, path: "/api/v1/nope", status: http.StatusNotFound, contentType: "application/json", contains: `"code":"not_found"`},
		{name: "wrong method is JSON", method: http.MethodPatch, path: "/api/v1/books", status: http.StatusMethodNotAllowed, contentType: "application/json", contains: `"code":"method_not_allowed"`},
		{name: "swagger redirect", method: http.MethodGet, path: "/swagger", status: http.StatusMovedPermanently},
		{name: "swagger ui", method: http.MethodGet, path: "/swagger/index.html", status: http.StatusOK, contentType: "text/html", contains: "swagger-ui"},
		{name: "openapi spec", method: http.MethodGet, path: "/swagger/openapi.yaml", status: http.StatusOK, contentType: "application/yaml", contains: "openapi: 3"},
		{name: "unknown swagger file", method: http.MethodGet, path: "/swagger/missing.js", status: http.StatusNotFound, contentType: "application/json"},
		{name: "swagger init script", method: http.MethodGet, path: "/swagger/init.js", status: http.StatusOK, contentType: "text/javascript", contains: "SwaggerUIBundle"},
		{name: "bundled htmx", method: http.MethodGet, path: "/static/js/htmx.min.js", status: http.StatusOK, contentType: "javascript"},
		{name: "form helpers", method: http.MethodGet, path: "/static/js/forms.js", status: http.StatusOK, contentType: "javascript"},
		{name: "stylesheet", method: http.MethodGet, path: "/static/css/styles.css", status: http.StatusOK, contentType: "text/css"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := httptest.NewRecorder()
			router.ServeHTTP(res, httptest.NewRequest(tt.method, tt.path, nil))

			if res.Code != tt.status {
				t.Fatalf("status = %d, want %d", res.Code, tt.status)
			}
			if ct := res.Header().Get("Content-Type"); !strings.Contains(ct, tt.contentType) {
				t.Fatalf("Content-Type = %q, want it to contain %q", ct, tt.contentType)
			}
			if !strings.Contains(res.Body.String(), tt.contains) {
				t.Fatalf("body does not contain %q: %.300s", tt.contains, res.Body.String())
			}
		})
	}
}

// Swagger UI can keep the token in localStorage. On a shared computer the next person
// would find it there.
func TestSwaggerDoesNotKeepTheToken(t *testing.T) {
	res := httptest.NewRecorder()
	app.NewRouter().ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/swagger/init.js", nil))
	if strings.Contains(res.Body.String(), "persistAuthorization") {
		t.Fatalf("Swagger UI must forget the token when the page is closed: %s", res.Body.String())
	}
}

func TestWebFormsRejectCrossSiteRequests(t *testing.T) {
	tests := []struct {
		name    string
		path    string
		body    string
		ctype   string
		headers map[string]string
		want    int
	}{
		{name: "cross-site form post", path: "/books", headers: map[string]string{"Sec-Fetch-Site": "cross-site"}, want: http.StatusForbidden},
		{name: "foreign Origin", path: "/books", headers: map[string]string{"Origin": "https://evil.example"}, want: http.StatusForbidden},
		{name: "cross-site sign-in", path: "/login", headers: map[string]string{"Sec-Fetch-Site": "cross-site"}, want: http.StatusForbidden},
		{name: "cross-site registration", path: "/register", headers: map[string]string{"Sec-Fetch-Site": "cross-site"}, want: http.StatusForbidden},
		{name: "same-origin form post", path: "/books", headers: map[string]string{"Sec-Fetch-Site": "same-origin"}, want: http.StatusSeeOther},
		{name: "client without browser headers", path: "/books", want: http.StatusSeeOther},
		{
			name: "the JSON API is not affected", path: "/api/v1/books", ctype: "application/json",
			body:    `{"title":"Go","isbn":"1","author":"Alan Donovan","category":"Programming"}`,
			headers: map[string]string{"Sec-Fetch-Site": "cross-site"}, want: http.StatusCreated,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body, ctype := tt.body, tt.ctype
			if body == "" {
				body, ctype = "title=Go&isbn=1&author=Alan+Donovan&category=Programming", "application/x-www-form-urlencoded"
			}
			req := httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader(body))
			req.Header.Set("Content-Type", ctype)
			for key, value := range tt.headers {
				req.Header.Set(key, value)
			}
			res := httptest.NewRecorder()

			app.NewRouter().ServeHTTP(res, req)

			if res.Code != tt.want {
				t.Fatalf("status = %d, want %d; body: %s", res.Code, tt.want, res.Body.String())
			}
		})
	}
}

// With protection on, an anonymous visitor is sent to the sign-in page before any
// database access, so a zero *gorm.DB is enough.
func TestProtectedWebRoutesSendAnonymousVisitorsToSignIn(t *testing.T) {
	router := app.NewRouterWithDB(&gorm.DB{}, app.WithAuthForWrites(true))
	tests := []struct {
		method   string
		path     string
		location string
	}{
		{method: http.MethodGet, path: "/books/new", location: "/login?next=%2Fbooks%2Fnew"},
		{method: http.MethodGet, path: "/books/7/edit", location: "/login?next=%2Fbooks%2F7%2Fedit"},
		{method: http.MethodPost, path: "/books", location: "/login"},
		{method: http.MethodPost, path: "/authors/7", location: "/login"},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			res := httptest.NewRecorder()
			router.ServeHTTP(res, httptest.NewRequest(tt.method, tt.path, nil))

			if res.Code != http.StatusSeeOther || res.Header().Get("Location") != tt.location {
				t.Fatalf("got %d to %q, want 303 to %q", res.Code, res.Header().Get("Location"), tt.location)
			}
		})
	}

	res := httptest.NewRecorder()
	router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/login?next=/books/new", nil))
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `name="next" value="/books/new"`) {
		t.Fatalf("sign-in page: status %d, body %s", res.Code, res.Body.String())
	}
}

// Every response carries the browser protections; Swagger UI gets its own policy,
// which still forbids framing.
func TestSecurityHeaders(t *testing.T) {
	router := app.NewRouter()
	tests := []struct {
		name   string
		path   string
		policy string
	}{
		{name: "HTML page", path: "/books", policy: middleware.ContentSecurityPolicy},
		{name: "JSON API", path: "/api/v1/books", policy: middleware.ContentSecurityPolicy},
		{name: "JSON error", path: "/api/v1/nope", policy: middleware.ContentSecurityPolicy},
		{name: "static file", path: "/static/css/styles.css", policy: middleware.ContentSecurityPolicy},
		{name: "Swagger UI", path: "/swagger/index.html", policy: middleware.SwaggerContentSecurityPolicy},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := httptest.NewRecorder()
			router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, tt.path, nil))

			want := map[string]string{
				"Content-Security-Policy": tt.policy,
				"X-Frame-Options":         "DENY",
				"X-Content-Type-Options":  "nosniff",
				"Referrer-Policy":         "same-origin",
			}
			for name, value := range want {
				if got := res.Header().Get(name); got != value {
					t.Fatalf("%s = %q, want %q", name, got, value)
				}
			}
			if !strings.Contains(tt.policy, "frame-ancestors 'none'") || strings.Contains(tt.policy, "script-src 'self' 'unsafe-inline'") {
				t.Fatalf("the policy must forbid framing and inline scripts: %s", tt.policy)
			}
		})
	}
}

// The Content-Security-Policy blocks inline scripts, inline event handlers and style
// attributes. A page that uses them would break without an error on the server, so
// every page is checked here.
func TestPagesHaveNoInlineScriptsOrStyles(t *testing.T) {
	router := app.NewRouter()
	create := httptest.NewRequest(http.MethodPost, "/api/v1/books",
		strings.NewReader(`{"title":"Go","isbn":"1","author":"Alan Donovan","category":"Programming"}`))
	create.Header.Set("Content-Type", "application/json")
	created := httptest.NewRecorder()
	router.ServeHTTP(created, create)
	if created.Code != http.StatusCreated {
		t.Fatalf("create a book for the pages: status %d", created.Code)
	}

	scriptTag := regexp.MustCompile(`<script[^>]*>`)
	inlineAttr := regexp.MustCompile(`\s(on[a-z]+|style)\s*=`)
	for _, path := range []string{"/", "/books", "/books/new", "/books/1/edit", "/authors", "/authors/1/edit", "/login", "/register"} {
		t.Run(path, func(t *testing.T) {
			res := httptest.NewRecorder()
			router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
			if res.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", res.Code)
			}
			body := res.Body.String()
			for _, tag := range scriptTag.FindAllString(body, -1) {
				if !strings.Contains(tag, " src=") {
					t.Fatalf("inline script: %s", tag)
				}
			}
			if match := inlineAttr.FindString(body); match != "" {
				t.Fatalf("inline handler or style attribute %q in %.300s", match, body[max(0, strings.Index(body, match)-150):])
			}
		})
	}
}
