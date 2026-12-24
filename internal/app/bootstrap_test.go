package app

import (
	"bytes"
	"context"
	"log"
	"strings"
	"testing"
	"time"

	"libratrack/internal/auth"
	"libratrack/internal/model"
	"libratrack/internal/repository"
)

// adminUsers is an in-memory store with the methods that EnsureAdmin needs.
type adminUsers struct {
	repository.UserRepository
	accounts []model.User
}

func (a *adminUsers) Create(_ context.Context, user *model.User) error {
	user.ID = len(a.accounts) + 1
	a.accounts = append(a.accounts, *user)
	return nil
}

func (a *adminUsers) GetByEmail(_ context.Context, email string) (model.User, error) {
	for _, user := range a.accounts {
		if user.Email == email {
			return user, nil
		}
	}
	return model.User{}, repository.ErrNotFound
}

func (a *adminUsers) UpdateRole(_ context.Context, id int, role string) (model.User, error) {
	for i := range a.accounts {
		if a.accounts[i].ID == id {
			a.accounts[i].Role = role
			return a.accounts[i], nil
		}
	}
	return model.User{}, repository.ErrNotFound
}

// Registration is public, so a stranger can own the account of ADMIN_EMAIL before the
// operator sets it. Such an account must not become admin with the stranger's password.
func TestEnsureAdmin(t *testing.T) {
	const operator, stranger = "operator-password", "stranger-password"
	hashes := map[string]string{}
	for _, password := range []string{operator, stranger} {
		hash, err := auth.HashPassword(password)
		if err != nil {
			t.Fatalf("hash password: %v", err)
		}
		hashes[password] = hash
	}
	account := func(role, password string) []model.User {
		return []model.User{{
			ID: 7, Email: "admin@example.com", Role: role, PasswordHash: hashes[password],
			CreatedAt: time.Date(2026, 12, 3, 10, 30, 0, 0, time.UTC),
		}}
	}
	tests := []struct {
		name          string
		accounts      []model.User
		adminPassword string
		wantRole      string // role of the account after the call, "" for no account
		wantErr       string
		wantLog       string
	}{
		{name: "a missing account is created", adminPassword: operator, wantRole: model.RoleAdmin},
		{name: "a missing account needs a password", wantErr: "admin password"},
		{name: "the password proves the owner", accounts: account(model.RoleReader, operator), adminPassword: operator, wantRole: model.RoleAdmin},
		{name: "another password stops the start", accounts: account(model.RoleReader, stranger), adminPassword: operator, wantRole: model.RoleReader, wantErr: "account 7, created 2026-12-03"},
		{name: "without a password the log names the account", accounts: account(model.RoleLibrarian, stranger), wantRole: model.RoleAdmin, wantLog: "account 7, created 2026-12-03"},
		{name: "an admin with this password", accounts: account(model.RoleAdmin, operator), adminPassword: operator, wantRole: model.RoleAdmin},
		{name: "an admin without ADMIN_PASSWORD", accounts: account(model.RoleAdmin, stranger), wantRole: model.RoleAdmin},
		{name: "a changed ADMIN_PASSWORD does not change the account", accounts: account(model.RoleAdmin, stranger), adminPassword: operator, wantRole: model.RoleAdmin, wantLog: "ADMIN_PASSWORD is not the password of account 7"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			previous := log.Writer()
			log.SetOutput(&out)
			t.Cleanup(func() { log.SetOutput(previous) })
			users := &adminUsers{accounts: tt.accounts}

			err := EnsureAdmin(context.Background(), users, " Admin@Example.com ", tt.adminPassword)

			if (err != nil) != (tt.wantErr != "") || (err != nil && !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}
			if (out.Len() > 0) != (tt.wantLog != "") || !strings.Contains(out.String(), tt.wantLog) {
				t.Fatalf("log = %q, want %q", out.String(), tt.wantLog)
			}
			user, err := users.GetByEmail(context.Background(), "admin@example.com")
			if (err == nil) != (tt.wantRole != "") || user.Role != tt.wantRole {
				t.Fatalf("account = %+v, %v; want role %q", user, err, tt.wantRole)
			}
			if len(tt.accounts) > 0 && user.PasswordHash != tt.accounts[0].PasswordHash {
				t.Fatal("an existing account must keep its password")
			}
		})
	}
}
