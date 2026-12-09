package auth

import (
	"context"
	"errors"

	"libratrack/internal/model"
	"libratrack/internal/repository"
)

// ErrInvalidCredentials is returned for an unknown email and for a wrong password alike.
var ErrInvalidCredentials = errors.New("invalid email or password")

// UserFinder looks up an account by its normalized email and returns
// repository.ErrNotFound for an unknown one. repository.UserRepository satisfies it.
type UserFinder interface {
	GetByEmail(ctx context.Context, email string) (model.User, error)
}

// Authenticate returns the account with this email and password. An unknown or
// malformed email still runs a bcrypt comparison, so the response time does not
// reveal which emails have accounts.
func Authenticate(ctx context.Context, users UserFinder, email, password string) (model.User, error) {
	normalized, err := NormalizeEmail(email)
	if err != nil {
		CompareWithDummy(password)
		return model.User{}, ErrInvalidCredentials
	}
	user, err := users.GetByEmail(ctx, normalized)
	if errors.Is(err, repository.ErrNotFound) {
		CompareWithDummy(password)
		return model.User{}, ErrInvalidCredentials
	}
	if err != nil {
		return model.User{}, err
	}
	if ComparePassword(password, user.PasswordHash) != nil {
		return model.User{}, ErrInvalidCredentials
	}
	return user, nil
}
