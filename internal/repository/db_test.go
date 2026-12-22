package repository

import (
	"bytes"
	"strings"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"libratrack/internal/model"
)

// The SQL log must name the queries, but not the values in them: emails and password
// hashes are personal data. A dry run builds and logs the SQL without a database.
func TestSQLLogHidesValues(t *testing.T) {
	const email, hash = "secret@example.com", "$2a$10$secret-hash"
	var out bytes.Buffer
	config := gormConfig(&out, "info")
	config.DryRun, config.DisableAutomaticPing = true, true
	db, err := gorm.Open(postgres.Open("postgres://nobody@localhost/none"), config)
	if err != nil {
		t.Fatalf("open a dry-run database: %v", err)
	}

	db.Create(&model.User{Email: email, PasswordHash: hash, Role: model.RoleReader})
	db.Where("email = ?", email).First(&model.User{})
	var found bool // Scan writes to the log in its own way
	db.Raw("SELECT EXISTS (SELECT 1 FROM users WHERE email = ?)", email).Scan(&found)

	for _, want := range []string{`INSERT INTO "users"`, `SELECT * FROM "users"`, `SELECT EXISTS`} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("the log must contain %s, got: %s", want, out.String())
		}
	}
	for _, secret := range []string{email, hash} {
		if strings.Contains(out.String(), secret) {
			t.Fatalf("the log must not contain %q, got: %s", secret, out.String())
		}
	}
}
