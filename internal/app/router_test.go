package app_test

import (
	"html"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"libratrack/internal/middleware"
)

func TestRouterBasics(t *testing.T) {
	p := newProductWithoutDB(t)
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
		{name: "start page with a live clock", method: http.MethodGet, path: "/", status: http.StatusOK, contentType: "text/html", contains: `hx-get="/clock" hx-trigger="every 2s" data-quiet`},
		{name: "bundled htmx", method: http.MethodGet, path: "/static/js/htmx.min.js", status: http.StatusOK, contentType: "javascript"},
		{name: "form helpers", method: http.MethodGet, path: "/static/js/forms.js", status: http.StatusOK, contentType: "javascript"},
		{name: "stylesheet", method: http.MethodGet, path: "/static/css/styles.css", status: http.StatusOK, contentType: "text/css"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := p.browse("", httptest.NewRequest(tt.method, tt.path, nil))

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

// Every open start page asks for the time 1800 times an hour, so the answer must not cost a
// query, not even for the user of the session. Without a database every query is a 500.
func TestClockNeedsNoDatabase(t *testing.T) {
	p := newProductWithoutDB(t)
	token := newToken(t, jwtSecret, 1)
	if res := p.open(token, "/"); res.Code != http.StatusInternalServerError {
		t.Fatalf("the start page must look for the user here, got %d", res.Code)
	}

	res := p.open(token, "/clock")
	if _, err := time.Parse(time.RFC1123, res.Body.String()); err != nil || res.Code != http.StatusOK {
		t.Fatalf("got %d %q, want only the time: %v", res.Code, res.Body.String(), err)
	}
	if kind := res.Header().Get("Content-Type"); kind != "text/plain; charset=utf-8" {
		t.Fatalf("Content-Type = %q, want text/plain", kind)
	}
}

// Swagger UI can keep the token in localStorage. On a shared computer the next person
// would find it there.
func TestSwaggerDoesNotKeepTheToken(t *testing.T) {
	script := newProductWithoutDB(t).open("", "/swagger/init.js").Body.String()
	if strings.Contains(script, "persistAuthorization") {
		t.Fatalf("Swagger UI must forget the token when the page is closed: %s", script)
	}
}

// htmx can keep copies of visited pages in localStorage. They hold the email of the user
// and would stay there after signing out, for the next person at a shared computer. The
// Back button would show that person the sign-in form with the typed password.
func TestPagesLeaveNoCopiesInTheBrowser(t *testing.T) {
	p := newProductWithoutDB(t)
	page := html.UnescapeString(p.open("", "/").Body.String())
	if !strings.Contains(page, `<meta name="htmx-config"`) || !strings.Contains(page, `"historyCacheSize":0`) {
		t.Fatalf("the htmx configuration must turn off the history cache: %.600s", page)
	}
	if script := p.open("", "/static/js/forms.js").Body.String(); !strings.Contains(script, `addEventListener("pagehide"`) {
		t.Fatal("forms.js must clear the password fields when the user leaves a page")
	}
}

// A request that passes the check of the origin comes from a visitor here, so the answer
// is the sign-in page or, in the JSON API, 401.
func TestWebFormsRejectCrossSiteRequests(t *testing.T) {
	p := newProductWithoutDB(t)
	tests := []struct {
		name    string
		path    string
		headers map[string]string
		want    int
	}{
		{name: "cross-site form post", path: "/books", headers: map[string]string{"Sec-Fetch-Site": "cross-site"}, want: http.StatusForbidden},
		{name: "foreign Origin", path: "/books", headers: map[string]string{"Origin": "https://evil.example"}, want: http.StatusForbidden},
		{name: "cross-site sign-in", path: "/login", headers: map[string]string{"Sec-Fetch-Site": "cross-site"}, want: http.StatusForbidden},
		{name: "cross-site registration", path: "/register", headers: map[string]string{"Sec-Fetch-Site": "cross-site"}, want: http.StatusForbidden},
		{name: "cross-site change of the password", path: "/account", headers: map[string]string{"Sec-Fetch-Site": "cross-site"}, want: http.StatusForbidden},
		{name: "cross-site sign-out", path: "/logout", headers: map[string]string{"Sec-Fetch-Site": "cross-site"}, want: http.StatusForbidden},
		{name: "same-origin form post", path: "/books", headers: map[string]string{"Sec-Fetch-Site": "same-origin"}, want: http.StatusSeeOther},
		{name: "client without browser headers", path: "/books", want: http.StatusSeeOther},
		{name: "the JSON API is not affected", path: "/api/v1/books", headers: map[string]string{"Sec-Fetch-Site": "cross-site"}, want: http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tt.path, nil)
			for key, value := range tt.headers {
				req.Header.Set(key, value)
			}
			res := p.browse("", req)
			if res.Code != tt.want {
				t.Fatalf("status = %d, want %d; body: %s", res.Code, tt.want, res.Body.String())
			}
			// A handler that runs after the refusal would add its own answer.
			if tt.want == http.StatusForbidden && res.Body.String() != "cross-origin request rejected" {
				t.Fatalf("the refused request went on: %s", res.Body.String())
			}
		})
	}
}

// A visitor is sent to the sign-in page before any database access: a browser follows
// Location, htmx follows HX-Redirect. Only a page is worth coming back to.
func TestProtectedWebRoutesSendAnonymousVisitorsToSignIn(t *testing.T) {
	p := newProductWithoutDB(t)
	tests := []struct {
		method   string
		path     string
		location string
	}{
		{method: http.MethodGet, path: "/books/new", location: "/login?next=%2Fbooks%2Fnew"},
		{method: http.MethodGet, path: "/books/7/edit", location: "/login?next=%2Fbooks%2F7%2Fedit"},
		{method: http.MethodGet, path: "/account", location: "/login?next=%2Faccount"},
		{method: http.MethodPost, path: "/account", location: "/login"},
		{method: http.MethodPost, path: "/books", location: "/login"},
		{method: http.MethodPost, path: "/authors/7", location: "/login"},
		{method: http.MethodDelete, path: "/books/7", location: "/login"},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, nil)
			if res := p.browse("", req); res.Code != http.StatusSeeOther || res.Header().Get("Location") != tt.location {
				t.Errorf("got %d to %q, want 303 to %q", res.Code, res.Header().Get("Location"), tt.location)
			}
			req.Header.Set("HX-Request", "true")
			if res := p.browse("", req); res.Code != http.StatusUnauthorized || res.Header().Get("HX-Redirect") != tt.location || res.Body.Len() != 0 {
				t.Errorf("htmx got %d to %q, want 401 to %q and no page: %s", res.Code, res.Header().Get("HX-Redirect"), tt.location, res.Body.String())
			}
		})
	}
}

// Every response carries the browser protections; Swagger UI gets its own policy,
// which still forbids framing.
func TestSecurityHeaders(t *testing.T) {
	p := newProductWithoutDB(t)
	tests := []struct {
		name   string
		path   string
		policy string
	}{
		{name: "HTML page", path: "/", policy: middleware.ContentSecurityPolicy},
		{name: "JSON", path: "/health", policy: middleware.ContentSecurityPolicy},
		{name: "JSON error", path: "/api/v1/nope", policy: middleware.ContentSecurityPolicy},
		{name: "static file", path: "/static/css/styles.css", policy: middleware.ContentSecurityPolicy},
		{name: "Swagger UI", path: "/swagger/index.html", policy: middleware.SwaggerContentSecurityPolicy},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := p.open("", tt.path)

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
	p, librarian := newLibrary(t, 1)
	scriptTag := regexp.MustCompile(`<script[^>]*>`)
	inlineAttr := regexp.MustCompile(`\s(on[a-z]+|style)\s*=`)
	for path, token := range map[string]string{
		"/": "", "/books": librarian, "/books/new": librarian, "/books/1/edit": librarian,
		"/authors": librarian, "/authors/1/edit": librarian, "/login": "", "/register": "", "/account": librarian,
	} {
		t.Run(path, func(t *testing.T) {
			res := p.open(token, path)
			body := res.Body.String()
			if res.Code != http.StatusOK || !strings.Contains(body, `src="/static/js/htmx.min.js"`) {
				t.Fatalf("status = %d, want 200 and a page with htmx", res.Code)
			}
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
