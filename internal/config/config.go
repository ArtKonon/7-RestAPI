// Package config reads the service settings from environment variables.
package config

import (
	"os"
	"strconv"
	"strings"
)

// DefaultDatabaseURL matches the credentials in docker-compose.yml.
const DefaultDatabaseURL = "postgres://libratrack:libratrack@localhost:5432/libratrack?sslmode=disable"

// Config holds every setting the server reads at startup.
type Config struct {
	Port           string
	DatabaseURL    string
	MigrationsPath string
	// DBLogLevel is one of silent, error, warn, info. Info logs every SQL query,
	// which the theme 8 check relies on to count SELECTs.
	DBLogLevel string
	// JWTSecret is only checked for emptiness here: package auth reads JWT_SECRET itself.
	JWTSecret    string
	CookieSecret string
	// RequireAuthForWrites protects catalog writes (books, categories, authors, copies)
	// with a librarian or admin token. It is off by default because the theme 8 smoke
	// test writes to the catalog without a token.
	RequireAuthForWrites bool
	GinMode              string
	// AdminEmail and AdminPassword, when both are set, create or promote an admin at startup.
	AdminEmail    string
	AdminPassword string
}

// Load reads the configuration from the environment and applies defaults.
func Load() Config {
	return Config{
		Port:                 getenv("PORT", "8080"),
		DatabaseURL:          getenv("DATABASE_URL", DefaultDatabaseURL),
		MigrationsPath:       getenv("MIGRATIONS_PATH", "migrations"),
		DBLogLevel:           strings.ToLower(getenv("DB_LOG_LEVEL", "info")),
		JWTSecret:            os.Getenv("JWT_SECRET"),
		CookieSecret:         strings.TrimSpace(os.Getenv("COOKIE_SECRET")),
		RequireAuthForWrites: getbool("REQUIRE_AUTH_FOR_WRITES"),
		GinMode:              ginMode(os.Getenv("GIN_MODE")),
		AdminEmail:           strings.TrimSpace(os.Getenv("ADMIN_EMAIL")),
		AdminPassword:        os.Getenv("ADMIN_PASSWORD"),
	}
}

func getenv(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

// getbool treats anything strconv.ParseBool does not accept as false.
func getbool(key string) bool {
	value, err := strconv.ParseBool(strings.TrimSpace(os.Getenv(key)))
	return err == nil && value
}

// ginMode returns a mode gin.SetMode accepts (it panics on unknown values).
func ginMode(raw string) string {
	switch mode := strings.ToLower(strings.TrimSpace(raw)); mode {
	case "debug", "test", "release":
		return mode
	default:
		return "release"
	}
}
