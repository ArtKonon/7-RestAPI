package auth

import (
	"context"
	"errors"

	"libratrack/internal/model"
	"libratrack/internal/repository"
)

// ErrInvalidCredentials is returned for an unknown email and for a wrong password alike.
var ErrInvalidCredentials = errors.New("invalid email or password")

// Authenticate returns the account with this email and password. An unknown or
// malformed email still runs a bcrypt comparison, so the response time does not
// reveal which emails have accounts.
func Authenticate(ctx context.Context, store *repository.Store, email, password string) (model.User, error) {
	normalized, err := NormalizeEmail(email)
	if err != nil {
		CompareWithDummy(password)
		return model.User{}, ErrInvalidCredentials
	}
	user, err := store.UserByEmail(ctx, normalized)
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
