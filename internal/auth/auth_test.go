package auth_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	jwt "github.com/golang-jwt/jwt/v5"

	"libratrack/internal/auth"
	"libratrack/internal/model"
	"libratrack/internal/repository"
	"libratrack/internal/testdb"
)

const secret = "auth-test-secret-0123456789abcdef"

func TestHashPasswordAndCompare(t *testing.T) {
	hash, err := auth.HashPassword("super-secret")
	if err != nil {
		t.Fatalf("HashPassword returned error: %v", err)
	}
	if hash == "super-secret" {
		t.Fatal("HashPassword must not return the raw password")
	}
	if err := auth.ComparePassword("super-secret", hash); err != nil {
		t.Fatalf("ComparePassword must accept the same password: %v", err)
	}
	if err := auth.ComparePassword("wrong-pass", hash); err == nil {
		t.Fatal("ComparePassword must reject a wrong password")
	}
}

// The email column holds 255 characters; a longer address must not reach the database.
func TestNormalizeEmailLimitsTheLength(t *testing.T) {
	const domain = "@example.com"
	longest := strings.Repeat("a", 255-len(domain)) + domain
	if got, err := auth.NormalizeEmail(longest); err != nil || got != longest {
		t.Fatalf("an address of 255 characters must be valid, got error %v", err)
	}
	if _, err := auth.NormalizeEmail("a" + longest); !errors.Is(err, auth.ErrInvalidEmail) {
		t.Fatalf("an address of 256 characters: got %v, want ErrInvalidEmail", err)
	}
}

func TestNormalizeEmail(t *testing.T) {
	tests := []struct {
		raw     string
		want    string
		wantErr error
	}{
		{raw: "  Alice@Example.COM ", want: "alice@example.com"},
		{raw: "bob@example.com", want: "bob@example.com"},
		{raw: "", wantErr: auth.ErrInvalidEmail},
		{raw: "not-an-email", wantErr: auth.ErrInvalidEmail},
		{raw: "Alice <alice@example.com>", wantErr: auth.ErrInvalidEmail},
	}
	for _, tt := range tests {
		if got, err := auth.NormalizeEmail(tt.raw); got != tt.want || !errors.Is(err, tt.wantErr) {
			t.Errorf("NormalizeEmail(%q) = %q, %v; want %q, %v", tt.raw, got, err, tt.want, tt.wantErr)
		}
	}
}

// The minimum counts characters, as a person does. The maximum counts bytes, as bcrypt does.
func TestValidatePassword(t *testing.T) {
	const cyrillic = "\u0436" // one character of 2 bytes
	for _, tt := range []struct {
		letter string
		count  int
		want   error
	}{
		{"x", 7, auth.ErrShortPassword},
		{"x", 8, nil},
		{"x", 72, nil},
		{"x", 73, auth.ErrLongPassword},
		{cyrillic, 4, auth.ErrShortPassword},
		{cyrillic, 7, auth.ErrShortPassword},
		{cyrillic, 8, nil},
		{cyrillic, 36, nil},
		{cyrillic, 37, auth.ErrLongPassword},
	} {
		if err := auth.ValidatePassword(strings.Repeat(tt.letter, tt.count)); !errors.Is(err, tt.want) {
			t.Errorf("%d times %q: got %v, want %v", tt.count, tt.letter, err, tt.want)
		}
	}
}

// sign makes a token that the service did not issue.
func sign(t *testing.T, method jwt.SigningMethod, key any, claims jwt.MapClaims) string {
	t.Helper()
	token, err := jwt.NewWithClaims(method, claims).SignedString(key)
	if err != nil {
		t.Fatalf("sign a token: %v", err)
	}
	return token
}

// With an empty secret anybody could sign a token.
func TestNewServiceNeedsASecret(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("NewService must refuse an empty secret")
		}
	}()
	auth.NewService(repository.NewStore(nil), "")
}

// Everybody can read a token, and a role in it could be out of date.
func TestTokenHoldsOnlyTheUserAndTheTime(t *testing.T) {
	ann := model.User{ID: 7, SessionVersion: 3, Email: "ann@example.com", Role: model.RoleAdmin}
	token, err := auth.NewService(repository.NewStore(nil), secret).Token(ann, 2*time.Hour)
	if err != nil {
		t.Fatalf("Token: %v", err)
	}
	claims := jwt.MapClaims{}
	if _, _, err := jwt.NewParser().ParseUnverified(token, claims); err != nil {
		t.Fatalf("read the token: %v", err)
	}
	if names := slices.Sorted(maps.Keys(claims)); !slices.Equal(names, []string{"exp", "iat", "nbf", "session_version", "user_id"}) {
		t.Fatalf("the token holds %v, want only the user id, the session version and the times", names)
	}
	if claims["user_id"] != 7.0 || claims["session_version"] != 3.0 || claims["exp"].(float64)-claims["iat"].(float64) != 2*60*60 {
		t.Fatalf("got %v, want the user 7 with the session version 3 for 2 hours", claims)
	}
}

// There is no database here, so a token that passes the check by mistake is a panic.
func TestUserByTokenRefusesBadTokens(t *testing.T) {
	service := auth.NewService(repository.NewStore(nil), secret)
	valid := jwt.MapClaims{"user_id": 1, "exp": time.Now().Add(time.Hour).Unix()}
	for name, token := range map[string]string{
		"empty":                "",
		"garbage":              "not-a-jwt",
		"expired":              sign(t, jwt.SigningMethodHS256, []byte(secret), jwt.MapClaims{"user_id": 1, "exp": time.Now().Add(-time.Minute).Unix()}),
		"no expiry":            sign(t, jwt.SigningMethodHS256, []byte(secret), jwt.MapClaims{"user_id": 1}),
		"wrong secret":         sign(t, jwt.SigningMethodHS256, []byte("other-secret"), valid),
		"other HMAC algorithm": sign(t, jwt.SigningMethodHS512, []byte(secret), valid),
		"alg none":             sign(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, valid),
	} {
		if user, err := service.UserByToken(t.Context(), token); !errors.Is(err, auth.ErrUnauthorized) {
			t.Errorf("%s: got %+v, %v; want ErrUnauthorized", name, user, err)
		}
		// Anybody can write the id of another user into such a token.
		if err := service.SignOut(t.Context(), token); err != nil {
			t.Errorf("%s: SignOut must end nothing, got %v", name, err)
		}
	}
}

func TestUserByToken(t *testing.T) {
	db := testdb.Schema(t)
	store := repository.NewStore(db)
	service := auth.NewService(store, secret)
	ann, err := store.CreateUser(t.Context(), model.User{Email: "ann@example.com", Role: model.RoleReader})
	if err != nil {
		t.Fatalf("create the account: %v", err)
	}
	token := func(user model.User) string {
		t.Helper()
		token, err := service.Token(user, time.Hour)
		if err != nil {
			t.Fatalf("Token: %v", err)
		}
		return token
	}

	// Tokens had a role and no session version before. They still work until the user signs out
	// for the first time, but the role comes from the database.
	old := sign(t, jwt.SigningMethodHS256, []byte(secret), jwt.MapClaims{"user_id": ann.ID, "role": "admin", "exp": time.Now().Add(time.Hour).Unix()})
	tokens := map[string]string{"new token": token(ann), "old token": old}
	for name, token := range tokens {
		if user, err := service.UserByToken(t.Context(), token); err != nil || user.ID != ann.ID || user.Email != ann.Email || user.Role != model.RoleReader {
			t.Errorf("%s: got %+v, %v; want the stored account %+v", name, user, err, ann)
		}
	}
	for name, user := range map[string]model.User{
		"a removed account":       {ID: ann.ID + 1},
		"a later session version": {ID: ann.ID, SessionVersion: 1}, // the database came back from a backup
	} {
		if found, err := service.UserByToken(t.Context(), token(user)); !errors.Is(err, auth.ErrUnauthorized) {
			t.Errorf("%s: got %+v, %v; want ErrUnauthorized", name, found, err)
		}
	}

	// The user can close the browser before the answer comes. That cancels the request, but the
	// sign-out must go on.
	closed, cancel := context.WithCancel(t.Context())
	cancel()
	if err := service.SignOut(closed, old); err != nil {
		t.Fatalf("SignOut: %v", err)
	}
	for name, token := range tokens {
		if user, err := service.UserByToken(t.Context(), token); !errors.Is(err, auth.ErrUnauthorized) {
			t.Errorf("%s after the sign-out: got %+v, %v; want ErrUnauthorized", name, user, err)
		}
	}

	if err := db.Exec("DROP TABLE users CASCADE").Error; err != nil {
		t.Fatalf("break the database: %v", err)
	}
	if _, err := service.UserByToken(t.Context(), token(ann)); !strings.Contains(fmt.Sprint(err), "SQLSTATE") || errors.Is(err, auth.ErrUnauthorized) {
		t.Errorf("without a table: got %v, want the error of the database", err)
	}
}
