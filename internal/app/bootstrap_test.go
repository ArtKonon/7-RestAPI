package app_test

import (
	"bytes"
	"fmt"
	"log"
	"strings"
	"testing"
	"time"

	"libratrack/internal/app"
	"libratrack/internal/auth"
	"libratrack/internal/model"
	"libratrack/internal/repository"
	"libratrack/internal/testdb"
)

// Registration is public, so a stranger can own the account of ADMIN_EMAIL before the
// operator sets it. Such an account must not become admin with the stranger's password.
func TestEnsureAdmin(t *testing.T) {
	const email, another = "bootstrap-test@example.com", "another password"
	hash, err := passwordHash()
	if err != nil {
		t.Fatalf("hash the password: %v", err)
	}
	tests := []struct {
		name          string
		role          string // role of the stored account, "" for no account
		adminPassword string // the stored account has the password of the other tests
		wantRole      string // role of the account after the call, "" for no account
		wantErr       string // %s is the id and the date of the account
		wantLog       string
	}{
		{name: "a missing account is created", adminPassword: password, wantRole: model.RoleAdmin},
		{name: "a missing account needs a password", wantErr: "admin password"},
		{name: "the password proves the owner", role: model.RoleReader, adminPassword: password, wantRole: model.RoleAdmin},
		{name: "another password stops the start", role: model.RoleReader, adminPassword: another, wantRole: model.RoleReader, wantErr: "belongs to %s"},
		{name: "without a password the log names the account", role: model.RoleLibrarian, wantRole: model.RoleAdmin, wantLog: "%s"},
		{name: "an admin with this password", role: model.RoleAdmin, adminPassword: password, wantRole: model.RoleAdmin},
		{name: "an admin without ADMIN_PASSWORD", role: model.RoleAdmin, wantRole: model.RoleAdmin},
		{name: "a changed ADMIN_PASSWORD does not change the account", role: model.RoleAdmin, adminPassword: another, wantRole: model.RoleAdmin, wantLog: "(ADMIN_EMAIL); it is used only to create the account. Change the password at /account"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			previous := log.Writer()
			log.SetOutput(&out)
			t.Cleanup(func() { log.SetOutput(previous) })
			store := repository.NewStore(testdb.Tx(t))
			if tt.role != "" {
				user, err := store.CreateUser(t.Context(), model.User{Email: email, Role: tt.role, PasswordHash: hash})
				if err != nil {
					t.Fatalf("create the account: %v", err)
				}
				account := fmt.Sprintf("account %d, created %s", user.ID, user.CreatedAt.UTC().Format(time.DateOnly))
				tt.wantErr = strings.Replace(tt.wantErr, "%s", account, 1)
				tt.wantLog = strings.Replace(tt.wantLog, "%s", account, 1)
			}

			err := app.EnsureAdmin(t.Context(), store, " Bootstrap-Test@Example.com ", tt.adminPassword)

			if (err != nil) != (tt.wantErr != "") || (err != nil && !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}
			if (out.Len() > 0) != (tt.wantLog != "") || !strings.Contains(out.String(), tt.wantLog) {
				t.Fatalf("log = %q, want %q", out.String(), tt.wantLog)
			}
			user, err := store.UserByEmail(t.Context(), email)
			if (err == nil) != (tt.wantRole != "") || user.Role != tt.wantRole {
				t.Fatalf("account = %+v, %v; want role %q", user, err, tt.wantRole)
			}
			if tt.wantRole != "" && user.PasswordHash != hash && auth.ComparePassword(password, user.PasswordHash) != nil {
				t.Fatal("a new account gets ADMIN_PASSWORD, an existing one keeps its password")
			}
		})
	}
}
