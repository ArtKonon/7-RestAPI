package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"

	pages "libratrack/web/templates/pages"
)

const profileCookieName = "libratrack_profile"

// Profile is what the /login page keeps in a signed cookie. It is a visitor profile
// with feedback, not an account: API accounts use JWT (see /api/v1/auth).
type Profile struct {
	Name     string
	Email    string
	Feedback string
}

// LoginPage handles GET /login.
func (h *Handler) LoginPage(w http.ResponseWriter, r *http.Request) {
	profile := h.readProfile(r)
	h.renderPage(w, r,
		pages.LoginPage(profile.Name, profile.Email, profile.Feedback, profile.Name, profile.Email, profile.Feedback),
		pages.LoginContent(profile.Name, profile.Email, profile.Feedback, profile.Name, profile.Email, profile.Feedback),
		http.StatusOK,
	)
}

// SaveProfile handles POST /login: it stores the profile and shows a summary with an
// empty form.
func (h *Handler) SaveProfile(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form data", http.StatusBadRequest)
		return
	}
	profile := Profile{
		Name:     strings.TrimSpace(r.FormValue("name")),
		Email:    strings.TrimSpace(r.FormValue("email")),
		Feedback: strings.TrimSpace(r.FormValue("feedback")),
	}
	h.saveProfile(w, r, profile)
	h.renderPage(w, r,
		pages.LoginPage("", "", "", profile.Name, profile.Email, profile.Feedback),
		pages.LoginContent("", "", "", profile.Name, profile.Email, profile.Feedback),
		http.StatusOK,
	)
}

func (h *Handler) saveProfile(w http.ResponseWriter, r *http.Request, profile Profile) {
	payload, err := json.Marshal(profile)
	if err != nil {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     profileCookieName,
		Value:    h.sign(base64.RawURLEncoding.EncodeToString(payload)),
		Path:     "/",
		MaxAge:   60 * 60 * 24 * 30,
		HttpOnly: true,
		Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
		SameSite: http.SameSiteLaxMode,
	})
}

// readProfile returns the profile from a cookie with a valid signature, or an empty one.
func (h *Handler) readProfile(r *http.Request) Profile {
	cookie, err := r.Cookie(profileCookieName)
	if err != nil {
		return Profile{}
	}
	encoded, ok := h.verify(cookie.Value)
	if !ok {
		return Profile{}
	}
	payload, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return Profile{}
	}
	var profile Profile
	if err := json.Unmarshal(payload, &profile); err != nil {
		return Profile{}
	}
	return profile
}

func (h *Handler) mac(value string) string {
	mac := hmac.New(sha256.New, h.cookieSecret)
	mac.Write([]byte(value))
	return hex.EncodeToString(mac.Sum(nil))
}

func (h *Handler) sign(value string) string {
	return value + "." + h.mac(value)
}

// verify checks the signature in constant time.
func (h *Handler) verify(raw string) (string, bool) {
	payload, signature, found := strings.Cut(raw, ".")
	if !found || payload == "" || signature == "" {
		return "", false
	}
	return payload, hmac.Equal([]byte(signature), []byte(h.mac(payload)))
}
