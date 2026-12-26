package auth

import (
	"context"
	"errors"
	"time"

	jwt "github.com/golang-jwt/jwt/v5"

	"libratrack/internal/model"
	"libratrack/internal/repository"
)

// ErrUnauthorized means that a token is not valid, that somebody ended it, or that its
// account is gone.
var ErrUnauthorized = errors.New("unauthorized")

// claims is what a token holds. It has no role: the server reads the role from the database.
type claims struct {
	UserID         int `json:"user_id"`
	SessionVersion int `json:"session_version"`
	jwt.RegisteredClaims
}

// Token returns a signed token (JWT) of user for the next ttl.
func (s *Service) Token(user model.User, ttl time.Duration) (string, error) {
	now := time.Now()
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
		UserID:         user.ID,
		SessionVersion: user.SessionVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}).SignedString(s.secret)
}

// read returns what a token holds, or ErrUnauthorized. It accepts only HS256, so a token
// with "alg": "none" or RS256 is refused.
func (s *Service) read(token string) (claims, error) {
	var found claims
	_, err := jwt.ParseWithClaims(token, &found,
		func(*jwt.Token) (any, error) { return s.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return claims{}, ErrUnauthorized
	}
	return found, nil
}

// UserByToken returns the account of a token, or ErrUnauthorized. It reads the account every
// time, so a sign-out, a new password, a changed role or a removed account takes effect at
// once.
func (s *Service) UserByToken(ctx context.Context, token string) (model.User, error) {
	found, err := s.read(token)
	if err != nil {
		return model.User{}, err
	}
	user, err := s.store.User(ctx, found.UserID)
	if errors.Is(err, repository.ErrNotFound) || err == nil && user.SessionVersion != found.SessionVersion {
		return model.User{}, ErrUnauthorized
	}
	return user, err
}

// SignOut ends every sign-in of the account of a token: all browsers and all API clients. A
// token that no longer works ends nothing, so an old one cannot sign the user out again.
func (s *Service) SignOut(ctx context.Context, token string) error {
	found, err := s.read(token)
	if err != nil {
		return nil
	}
	// The user may close the browser at once. This cancels ctx, but the sign-out must go on.
	return s.store.EndSessions(context.WithoutCancel(ctx), found.UserID, found.SessionVersion)
}
