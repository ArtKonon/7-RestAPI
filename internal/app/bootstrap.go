package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"libratrack/internal/auth"
	"libratrack/internal/model"
	"libratrack/internal/repository"
)

// EnsureAdmin makes sure an admin account with this email exists, so the admin routes
// can be used on a fresh database. A missing account is created with password.
//
// An existing account keeps its password. Registration is public and does not confirm
// the email, so the account may belong to a stranger who took the address first.
// Therefore it becomes admin only if password is its password. An empty password means
// that the operator knows the account; the log names it, so a mistake can be noticed.
// For an account that is admin already, the log says when password is not its password:
// a new ADMIN_PASSWORD does not change the password of the account.
func EnsureAdmin(ctx context.Context, store *repository.Store, email, password string) error {
	email, err := auth.NormalizeEmail(email)
	if err != nil {
		return fmt.Errorf("admin email: %w", err)
	}

	user, err := store.UserByEmail(ctx, email)
	switch {
	case errors.Is(err, repository.ErrNotFound):
		if err := auth.ValidatePassword(password); err != nil {
			return fmt.Errorf("admin password: %w", err)
		}
		hash, err := auth.HashPassword(password)
		if err != nil {
			return err
		}
		_, err = store.CreateUser(ctx, model.User{Email: email, PasswordHash: hash, Role: model.RoleAdmin})
		return err
	case err != nil:
		return err
	case user.Role == model.RoleAdmin:
		if password != "" && auth.ComparePassword(password, user.PasswordHash) != nil {
			log.Printf("warning: ADMIN_PASSWORD is not the password of account %d (ADMIN_EMAIL); "+
				"it is used only to create the account. Change the password at /account, then remove ADMIN_PASSWORD", user.ID)
		}
		return nil
	}

	account := fmt.Sprintf("account %d, created %s", user.ID, user.CreatedAt.UTC().Format(time.RFC3339))
	if password == "" {
		log.Printf("warning: %s, becomes admin because of ADMIN_EMAIL; make sure that it is yours", account)
	} else if auth.ComparePassword(password, user.PasswordHash) != nil {
		return fmt.Errorf("ADMIN_EMAIL belongs to %s, and ADMIN_PASSWORD is not its password. "+
			"If the account is yours, set ADMIN_PASSWORD to its password or leave it empty. "+
			"Otherwise use another ADMIN_EMAIL", account)
	}
	_, err = store.UpdateRole(ctx, user.ID, model.RoleAdmin)
	return err
}
