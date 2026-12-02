package app_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gorm.io/gorm"

	"libratrack/internal/app"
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
		{method: http.MethodPost, path: "/authors/Jane%20Austen", location: "/login"},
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
