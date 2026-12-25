package auth_test

import (
	"errors"
	"strings"
	"testing"

	"libratrack/internal/auth"
	"libratrack/internal/model"
	"libratrack/internal/repository"
	"libratrack/internal/testdb"
)

func TestRegister(t *testing.T) {
	db := testdb.Schema(t)
	store := repository.NewStore(db)
	ctx := t.Context()

	user, err := auth.Register(ctx, store, "  New@Example.COM ", "new-password-1")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	stored, err := store.UserByEmail(ctx, "new@example.com")
	if err != nil || stored.ID != user.ID || stored.Role != model.RoleReader {
		t.Fatalf("stored account %+v, %v; want a reader with id %d", stored, err, user.ID)
	}
	if err := auth.ComparePassword("new-password-1", stored.PasswordHash); err != nil {
		t.Fatalf("the stored hash must match the password: %v", err)
	}

	for _, tt := range []struct {
		name, email, password string
		want                  error
	}{
		{name: "malformed email", email: "not-an-email", password: "new-password-1", want: auth.ErrInvalidEmail},
		{name: "short password", email: "a@example.com", password: "1234567", want: auth.ErrInvalidPassword},
		{name: "password over 72 bytes", email: "a@example.com", password: strings.Repeat("x", 73), want: auth.ErrInvalidPassword},
		{name: "taken email", email: "new@EXAMPLE.com", password: "new-password-2", want: auth.ErrEmailTaken},
	} {
		if _, err := auth.Register(ctx, store, tt.email, tt.password); !errors.Is(err, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, err, tt.want)
		}
	}
	if users, err := store.Users(ctx); err != nil || len(users) != 1 {
		t.Fatalf("a refused registration must store nothing, got %+v, %v", users, err)
	}

	// A failure of the database is not a mistake of the client.
	if err := db.Exec("DROP TABLE users CASCADE").Error; err != nil {
		t.Fatalf("break the database: %v", err)
	}
	_, err = auth.Register(ctx, store, "a@example.com", "new-password-1")
	if err == nil || errors.Is(err, auth.ErrEmailTaken) || auth.IsInputError(err) {
		t.Fatalf("Register without a table: got %v, want the error of the database", err)
	}
}
