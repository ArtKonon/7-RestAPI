package auth

import (
	"context"
	"errors"
	"time"

	jwt "github.com/golang-jwt/jwt/v5"

	"libratrack/internal/model"
	"libratrack/internal/repository"
)

// ErrUnauthorized means that a token is not valid, or that its account is gone.
var ErrUnauthorized = errors.New("unauthorized")

// claims is what a token holds. It has no role: the server reads the role from the database.
type claims struct {
	UserID int `json:"user_id"`
	jwt.RegisteredClaims
}

// Token returns a signed token (JWT) of user for the next ttl.
func (s *Service) Token(user model.User, ttl time.Duration) (string, error) {
	now := time.Now()
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
		UserID: user.ID,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}).SignedString(s.secret)
}

// UserByToken returns the account of a token, or ErrUnauthorized. It accepts only HS256, so
// a token with "alg": "none" or RS256 is refused. It reads the account every time, so a
// changed role or a removed account takes effect at once.
func (s *Service) UserByToken(ctx context.Context, token string) (model.User, error) {
	var found claims
	_, err := jwt.ParseWithClaims(token, &found,
		func(*jwt.Token) (any, error) { return s.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return model.User{}, ErrUnauthorized
	}
	user, err := s.store.User(ctx, found.UserID)
	if errors.Is(err, repository.ErrNotFound) {
		return model.User{}, ErrUnauthorized
	}
	return user, err
}
