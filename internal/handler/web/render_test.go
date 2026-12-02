package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProfileCookieRoundTrip(t *testing.T) {
	h := NewHandler(nil, WithCookieSecret("test-secret"))
	profile := Profile{Name: "Alice", Email: "alice@example.com", Feedback: "Love it!"}
	rec := httptest.NewRecorder()
	h.saveProfile(rec, httptest.NewRequest(http.MethodPost, "/login", nil), profile)

	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected profile cookie to be set")
	}
	if !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("profile cookie must be HttpOnly and SameSite=Lax, got %+v", cookies[0])
	}

	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	req.AddCookie(cookies[0])
	if got := h.readProfile(req); got != profile {
		t.Fatalf("profile round trip mismatch: got %#v want %#v", got, profile)
	}
}

func TestProfileCookieRejectsForgedSignature(t *testing.T) {
	signer := NewHandler(nil, WithCookieSecret("secret-a"))
	reader := NewHandler(nil, WithCookieSecret("secret-b"))
	rec := httptest.NewRecorder()
	signer.saveProfile(rec, httptest.NewRequest(http.MethodPost, "/login", nil), Profile{Name: "Mallory"})

	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	req.AddCookie(rec.Result().Cookies()[0])
	if got := reader.readProfile(req); got != (Profile{}) {
		t.Fatalf("a cookie signed with another key must be ignored, got %#v", got)
	}

	req = httptest.NewRequest(http.MethodGet, "/login", nil)
	req.AddCookie(&http.Cookie{Name: profileCookieName, Value: "not-signed"})
	if got := reader.readProfile(req); got != (Profile{}) {
		t.Fatalf("an unsigned cookie must be ignored, got %#v", got)
	}
}
