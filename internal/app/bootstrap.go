package app

import (
	"context"
	"errors"
	"fmt"

	"libratrack/internal/auth"
	"libratrack/internal/model"
	"libratrack/internal/repository"
)

// EnsureAdmin makes sure an admin account with this email exists, so the admin routes
// can be used on a fresh database. A missing account is created with password; an
// existing one is promoted to admin and keeps its password.
func EnsureAdmin(ctx context.Context, users repository.UserRepository, email, password string) error {
	email, err := auth.NormalizeEmail(email)
	if err != nil {
		return fmt.Errorf("admin email: %w", err)
	}

	user, err := users.GetByEmail(ctx, email)
	switch {
	case errors.Is(err, repository.ErrNotFound):
		if err := auth.ValidatePassword(password); err != nil {
			return fmt.Errorf("admin password: %w", err)
		}
		hash, err := auth.HashPassword(password)
		if err != nil {
			return err
		}
		return users.Create(ctx, &model.User{Email: email, PasswordHash: hash, Role: model.RoleAdmin})
	case err != nil:
		return err
	case user.Role != model.RoleAdmin:
		_, err = users.UpdateRole(ctx, user.ID, model.RoleAdmin)
		return err
	}
	return nil
}
