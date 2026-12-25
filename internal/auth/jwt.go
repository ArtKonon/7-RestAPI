// Package auth hashes passwords with bcrypt and signs JWTs with HS256.
package auth

import (
	"errors"
	"net/mail"
	"os"
	"strings"
	"sync"
	"time"

	jwt "github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"libratrack/internal/validate"
)

const defaultTokenTTL = 24 * time.Hour

// Password length limits. bcrypt ignores everything after 72 bytes and
// bcrypt.GenerateFromPassword rejects longer input, so it is checked up front.
const (
	MinPasswordLength = 8
	MaxPasswordLength = 72
)

// Validation errors returned by NormalizeEmail and ValidatePassword.
var (
	ErrInvalidEmail    = errors.New("email must be a valid address")
	ErrInvalidPassword = errors.New("password must be 8 to 72 bytes long")
)

// Claims is the JWT payload: the user id, the role and the registered claims (exp, iat, nbf).
type Claims struct {
	UserID int    `json:"user_id"`
	Role   string `json:"role"`
	jwt.RegisteredClaims
}

// NormalizeEmail trims and lower-cases an email address and checks its syntax and
// length.
func NormalizeEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if validate.Text("email", email, validate.MaxNameLength) != nil {
		return "", ErrInvalidEmail
	}
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email {
		return "", ErrInvalidEmail
	}
	return email, nil
}

// ValidatePassword checks the length limits. The password is used exactly as given:
// it is never trimmed.
func ValidatePassword(password string) error {
	if len(password) < MinPasswordLength || len(password) > MaxPasswordLength {
		return ErrInvalidPassword
	}
	return nil
}

// HashPassword returns the bcrypt hash of password.
func HashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(bytes), nil
}

// ComparePassword returns nil when password matches passwordHash.
func ComparePassword(password, passwordHash string) error {
	return bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(password))
}

// dummyHash is computed once and compared against when a login names an unknown email.
var dummyHash = sync.OnceValue(func() string {
	hash, _ := HashPassword("libratrack-timing-equalizer")
	return hash
})

// CompareWithDummy spends the same time as ComparePassword on a real account, so the
// response time of a login does not reveal whether the email exists.
func CompareWithDummy(password string) {
	_ = ComparePassword(password, dummyHash())
}

// GenerateToken signs a token for the user. The secret is read from JWT_SECRET.
// A ttl of zero or less means 24 hours.
func GenerateToken(userID int, role string, ttl time.Duration) (string, error) {
	secret := os.Getenv("JWT_SECRET")
	if secret == "" {
		return "", errors.New("JWT_SECRET is not set")
	}
	if ttl <= 0 {
		ttl = defaultTokenTTL
	}

	now := time.Now()
	claims := Claims{
		UserID: userID,
		Role:   role,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(secret))
}

// ParseToken verifies the signature (HS256 only, so "alg": "none" or RS256 tokens are
// rejected) and requires an expiry in the future.
func ParseToken(tokenString string) (*Claims, error) {
	secret := []byte(os.Getenv("JWT_SECRET"))
	if len(secret) == 0 {
		return nil, errors.New("JWT_SECRET is not set")
	}

	token, err := jwt.ParseWithClaims(tokenString, &Claims{},
		func(*jwt.Token) (any, error) { return secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return nil, err
	}

	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid {
		return nil, errors.New("invalid token")
	}
	return claims, nil
}
