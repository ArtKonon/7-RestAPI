package repository

import (
	"errors"
	"fmt"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"libratrack/migrations"
)

// RunMigrations applies every up migration that the database does not have yet. The schema
// is managed only by these SQL files; GORM never creates or alters tables.
func RunMigrations(databaseURL string) error {
	files, err := iofs.New(migrations.Files, ".")
	if err != nil {
		return fmt.Errorf("read the migrations: %w", err)
	}
	m, err := migrate.NewWithSourceInstance("iofs", files, databaseURL)
	if err != nil {
		return fmt.Errorf("create migrate runner: %w", err)
	}
	defer func() {
		_, _ = m.Close()
	}()

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}
