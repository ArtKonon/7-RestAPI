package auth_test

import (
	"context"
	"errors"
	"testing"

	"libratrack/internal/auth"
	"libratrack/internal/model"
	"libratrack/internal/repository"
)

// creator records the accounts it is asked to store; err is returned instead, if set.
type creator struct {
	created []model.User
	err     error
}

func (c *creator) Create(_ context.Context, user *model.User) error {
	if c.err != nil {
		return c.err
	}
	user.ID = len(c.created) + 1
	c.created = append(c.created, *user)
	return nil
}

func TestRegisterCreatesReader(t *testing.T) {
	store := &creator{}

	user, err := auth.Register(context.Background(), store, "  New@Example.COM ", "new-password-1")

	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if user.ID != 1 || user.Email != "new@example.com" || user.Role != model.RoleReader {
		t.Fatalf("got %+v, want id 1, the normalized email and the reader role", user)
	}
	if len(store.created) != 1 || store.created[0].PasswordHash != user.PasswordHash {
		t.Fatalf("the account must be stored once, got %+v", store.created)
	}
	if err := auth.ComparePassword("new-password-1", user.PasswordHash); err != nil {
		t.Fatalf("the stored hash must match the password: %v", err)
	}
}

func TestRegisterRejectsBadInput(t *testing.T) {
	storeFailure := errors.New("connection refused")
	tests := []struct {
		name     string
		email    string
		password string
		storeErr error
		want     error
	}{
		{name: "malformed email", email: "not-an-email", password: "new-password-1", want: auth.ErrInvalidEmail},
		{name: "short password", email: "a@example.com", password: "1234567", want: auth.ErrInvalidPassword},
		{name: "password over 72 bytes", email: "a@example.com", password: string(make([]byte, 73)), want: auth.ErrInvalidPassword},
		{name: "taken email", email: "a@example.com", password: "new-password-1", storeErr: repository.ErrConflict, want: auth.ErrEmailTaken},
		{name: "store failure", email: "a@example.com", password: "new-password-1", storeErr: storeFailure, want: storeFailure},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &creator{err: tt.storeErr}

			_, err := auth.Register(context.Background(), store, tt.email, tt.password)

			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if len(store.created) != 0 {
				t.Fatalf("nothing must be stored, got %+v", store.created)
			}
		})
	}
}
