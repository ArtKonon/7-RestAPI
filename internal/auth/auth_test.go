package auth_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	jwt "github.com/golang-jwt/jwt/v5"

	"libratrack/internal/auth"
)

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
		wantErr bool
	}{
		{raw: "  Alice@Example.COM ", want: "alice@example.com"},
		{raw: "bob@example.com", want: "bob@example.com"},
		{raw: "", wantErr: true},
		{raw: "not-an-email", wantErr: true},
		{raw: "Alice <alice@example.com>", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			got, err := auth.NormalizeEmail(tt.raw)
			if (err != nil) != tt.wantErr {
				t.Fatalf("NormalizeEmail(%q) error = %v, wantErr %v", tt.raw, err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("NormalizeEmail(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}

func TestValidatePassword(t *testing.T) {
	tests := []struct {
		name     string
		password string
		wantErr  bool
	}{
		{name: "too short", password: "short", wantErr: true},
		{name: "minimum length", password: "12345678"},
		{name: "maximum length", password: string(make([]byte, 72))},
		{name: "too long for bcrypt", password: string(make([]byte, 73)), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := auth.ValidatePassword(tt.password); (err != nil) != tt.wantErr {
				t.Fatalf("ValidatePassword error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestGenerateAndParseTokenTable(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")

	tests := []struct {
		name   string
		userID int
		role   string
		ttl    time.Duration
	}{
		{name: "admin token", userID: 42, role: "admin", ttl: 24 * time.Hour},
		{name: "reader token with custom ttl", userID: 7, role: "reader", ttl: 2 * time.Hour},
		{name: "zero ttl uses default", userID: 1, role: "librarian", ttl: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			token, err := auth.GenerateToken(tt.userID, tt.role, tt.ttl)
			if err != nil {
				t.Fatalf("GenerateToken returned error: %v", err)
			}
			claims, err := auth.ParseToken(token)
			if err != nil {
				t.Fatalf("ParseToken returned error: %v", err)
			}
			if claims.UserID != tt.userID || claims.Role != tt.role {
				t.Fatalf("got user_id=%d role=%q, want %d %q", claims.UserID, claims.Role, tt.userID, tt.role)
			}
			if claims.ExpiresAt == nil {
				t.Fatal("token expiry must be set")
			}
		})
	}
}

func TestParseTokenRejectsBadTokens(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	now := time.Now()

	sign := func(method jwt.SigningMethod, key any, claims jwt.Claims) string {
		t.Helper()
		token, err := jwt.NewWithClaims(method, claims).SignedString(key)
		if err != nil {
			t.Fatalf("sign token: %v", err)
		}
		return token
	}
	valid := func(exp time.Time) auth.Claims {
		return auth.Claims{UserID: 1, Role: "admin", RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(exp)}}
	}

	tests := []struct {
		name  string
		token string
	}{
		{name: "garbage", token: "not-a-jwt"},
		{name: "expired", token: sign(jwt.SigningMethodHS256, []byte("test-secret"), valid(now.Add(-time.Minute)))},
		{name: "wrong secret", token: sign(jwt.SigningMethodHS256, []byte("other-secret"), valid(now.Add(time.Hour)))},
		{name: "other HMAC algorithm", token: sign(jwt.SigningMethodHS512, []byte("test-secret"), valid(now.Add(time.Hour)))},
		{name: "alg none", token: sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, valid(now.Add(time.Hour)))},
		{name: "no expiry", token: sign(jwt.SigningMethodHS256, []byte("test-secret"), auth.Claims{UserID: 1, Role: "admin"})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := auth.ParseToken(tt.token); err == nil {
				t.Fatal("ParseToken accepted a token it must reject")
			}
		})
	}
}

func TestGenerateTokenRequiresSecret(t *testing.T) {
	t.Setenv("JWT_SECRET", "")
	if _, err := auth.GenerateToken(1, "reader", time.Hour); err == nil {
		t.Fatal("GenerateToken must fail without JWT_SECRET")
	}
}
