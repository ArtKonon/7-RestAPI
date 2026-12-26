package auth

import (
	"errors"
	"net/mail"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"libratrack/internal/validate"
)

// Length limits of a password. The longest one is in bytes, because bcrypt refuses more.
const (
	MinPasswordLength = 8
	MaxPasswordLength = 72
)

// The mistakes in a registration and in a change of the password. The API and the pages show
// these texts.
var (
	ErrInvalidEmail  = errors.New("enter a valid email address, for example name@example.com")
	ErrShortPassword = errors.New("use a password of at least 8 characters")
	ErrLongPassword  = errors.New("this password is too long. Use at most 72 bytes; " +
		"a letter outside the English alphabet takes 2 to 4")
	ErrWrongPassword = errors.New("the current password is not correct")
)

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
	switch {
	case utf8.RuneCountInString(password) < MinPasswordLength:
		return ErrShortPassword
	case len(password) > MaxPasswordLength:
		return ErrLongPassword
	}
	return nil
}

// HashPassword returns the bcrypt hash of password.
func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

// ComparePassword returns nil when password matches passwordHash.
func ComparePassword(password, passwordHash string) error {
	return bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(password))
}

// dummyHash is the hash for a sign-in without an account. It is computed once.
var dummyHash = sync.OnceValue(func() string {
	hash, _ := HashPassword("libratrack-timing-equalizer")
	return hash
})
