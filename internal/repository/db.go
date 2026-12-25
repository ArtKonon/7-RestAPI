// Package repository stores the library in PostgreSQL: one store for each kind of record.
package repository

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Scan logs its query through a recorder of GORM, which has a filter of its own and
// ignores ParameterizedQueries (see gormConfig).
func init() {
	logger.RecorderParamsFilter = func(_ context.Context, sql string, _ ...any) (string, []any) { return sql, nil }
}

// NewDB opens a PostgreSQL connection pool. logLevel is one of silent, error, warn and
// info; info logs every SQL query, without the values in it.
func NewDB(dsn, logLevel string) (*gorm.DB, error) {
	if dsn == "" {
		return nil, errors.New("database URL is empty")
	}

	db, err := gorm.Open(postgres.Open(dsn), gormConfig(os.Stdout, logLevel))
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("get underlying db: %w", err)
	}
	sqlDB.SetMaxOpenConns(25)
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)
	sqlDB.SetConnMaxIdleTime(5 * time.Minute)
	return db, nil
}

// gormConfig returns the GORM settings of the server; the SQL log goes to out.
func gormConfig(out io.Writer, logLevel string) *gorm.Config {
	return &gorm.Config{
		Logger: logger.New(log.New(out, "", log.LstdFlags), logger.Config{
			SlowThreshold:             200 * time.Millisecond,
			LogLevel:                  parseLogLevel(logLevel),
			IgnoreRecordNotFoundError: true,
			// Log $1 instead of the values: they include emails and password hashes.
			ParameterizedQueries: true,
		}),
		// Constraint violations become gorm.ErrDuplicatedKey / gorm.ErrForeignKeyViolated.
		TranslateError: true,
		// Multi-statement writes use explicit transactions; single statements need none.
		SkipDefaultTransaction: true,
	}
}

func parseLogLevel(level string) logger.LogLevel {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "silent":
		return logger.Silent
	case "error":
		return logger.Error
	case "warn":
		return logger.Warn
	default:
		return logger.Info
	}
}
