// Package testdb gives tests the PostgreSQL database of TEST_DATABASE_URL. Without this
// variable the tests that need the database are skipped.
package testdb

import (
	"fmt"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"libratrack/internal/repository"
)

// migrations is relative to the folder of the package under test: go test runs there.
// Every package that uses testdb is two levels below the project root.
const migrations = "../../migrations"

// shared is the pool of one test binary, opened by the first test that needs it.
var shared = sync.OnceValues(func() (*gorm.DB, error) {
	return open(os.Getenv("TEST_DATABASE_URL"))
})

// open applies the SQL migrations, exactly as the server does, and connects.
func open(address string) (*gorm.DB, error) {
	if err := repository.RunMigrations(address, migrations); err != nil {
		return nil, err
	}
	return repository.NewDB(address, "warn")
}

func pool(t *testing.T) *gorm.DB {
	t.Helper()
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	db, err := shared()
	if err != nil {
		t.Fatalf("open the test database: %v", err)
	}
	return db
}

// Tx returns a transaction that is rolled back when the test ends, so tests do not see
// each other's rows and leave nothing behind. The repositories run their own
// transactions as savepoints inside it.
func Tx(t *testing.T) *gorm.DB {
	t.Helper()
	tx := pool(t).Begin()
	if tx.Error != nil {
		t.Fatalf("begin transaction: %v", tx.Error)
	}
	t.Cleanup(func() { tx.Rollback() })
	return tx
}

// Schema returns a pool on a new schema that holds only the demo data of the
// migrations. It is for tests that need parallel transactions, requests that may fail,
// or a known number of rows. The schema is dropped when the test ends.
func Schema(t *testing.T) *gorm.DB {
	t.Helper()
	admin := pool(t)
	// Packages run at the same time, each in its own process.
	schema := fmt.Sprintf("test_%d_%d", os.Getpid(), time.Now().UnixNano())
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		if err := admin.Exec("DROP SCHEMA " + schema + " CASCADE").Error; err != nil {
			t.Errorf("drop schema: %v", err)
		}
	})

	address, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatalf("parse TEST_DATABASE_URL: %v", err)
	}
	query := address.Query()
	query.Set("search_path", schema)
	address.RawQuery = query.Encode()
	db, err := open(address.String())
	if err != nil {
		t.Fatalf("open the new schema: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}
