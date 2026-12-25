package auth

import (
	"context"
	"errors"

	"libratrack/internal/model"
	"libratrack/internal/repository"
)

// ErrEmailTaken is returned by Register when an account with the email already exists.
var ErrEmailTaken = errors.New("email already registered")

// Register creates a reader account. Bad input gives ErrInvalidEmail,
// ErrInvalidPassword or ErrEmailTaken; any other error comes from the store.
// Only an administrator can give an account another role.
func Register(ctx context.Context, store *repository.Store, email, password string) (model.User, error) {
	normalized, err := NormalizeEmail(email)
	if err != nil {
		return model.User{}, err
	}
	if err := ValidatePassword(password); err != nil {
		return model.User{}, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return model.User{}, err
	}

	user, err := store.CreateUser(ctx, model.User{Email: normalized, PasswordHash: hash, Role: model.RoleReader})
	if errors.Is(err, repository.ErrConflict) {
		return model.User{}, ErrEmailTaken
	}
	return user, err
}

// IsInputError reports whether Register rejected err's input before hashing the
// password: a malformed email or a password of the wrong length.
func IsInputError(err error) bool {
	return errors.Is(err, ErrInvalidEmail) || errors.Is(err, ErrInvalidPassword)
}
