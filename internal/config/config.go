// Package config reads the service settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
)

// DefaultDatabaseURL matches the credentials in docker-compose.yml.
const DefaultDatabaseURL = "postgres://libratrack:libratrack@localhost:5432/libratrack?sslmode=disable"

// MinJWTSecretBytes is the shortest accepted JWT_SECRET. HS256 signs with SHA-256,
// so a key shorter than 32 bytes is weaker than the algorithm.
const MinJWTSecretBytes = 32

// Config holds every setting the server reads at startup.
type Config struct {
	Port           string
	DatabaseURL    string
	MigrationsPath string
	// DBLogLevel is one of silent, error, warn, info. Info logs every SQL query,
	// which the theme 8 check relies on to count SELECTs.
	DBLogLevel string
	// JWTSecret signs API tokens and browser sessions. It is required and only
	// validated here: package auth reads JWT_SECRET itself.
	JWTSecret string
	// RequireAuthForWrites protects catalog writes (books, categories, authors, copies)
	// with a librarian or admin account. It is on unless REQUIRE_AUTH_FOR_WRITES=false.
	RequireAuthForWrites bool
	GinMode              string
	// AdminEmail names the account that becomes admin at startup. AdminPassword creates
	// it when it does not exist and proves that an existing one is the operator's.
	AdminEmail    string
	AdminPassword string
	// TrustedProxies are the reverse proxies (IPs or CIDRs) whose X-Forwarded-For
	// header gives the client address. Empty means the peer address is the client.
	TrustedProxies []string
}

// Load reads the configuration from the environment, applies defaults and rejects
// settings the server cannot run safely with.
func Load() (Config, error) {
	logLevel, logLevelErr := getchoice("DB_LOG_LEVEL", "info", "silent", "error", "warn", "info")
	ginMode, ginModeErr := getchoice("GIN_MODE", "release", "debug", "test", "release")
	requireAuth, requireAuthErr := getbool("REQUIRE_AUTH_FOR_WRITES", true)
	cfg := Config{
		Port:                 getenv("PORT", "8080"),
		DatabaseURL:          getenv("DATABASE_URL", DefaultDatabaseURL),
		MigrationsPath:       getenv("MIGRATIONS_PATH", "migrations"),
		DBLogLevel:           logLevel,
		JWTSecret:            os.Getenv("JWT_SECRET"),
		RequireAuthForWrites: requireAuth,
		GinMode:              ginMode,
		AdminEmail:           strings.TrimSpace(os.Getenv("ADMIN_EMAIL")),
		AdminPassword:        os.Getenv("ADMIN_PASSWORD"),
		TrustedProxies:       getlist("TRUSTED_PROXIES"),
	}

	problems := []error{logLevelErr, ginModeErr, requireAuthErr} // errors.Join drops nil

	switch {
	case cfg.JWTSecret == "":
		problems = append(problems, errors.New("JWT_SECRET is required (generate one with: openssl rand -hex 32)"))
	case len(cfg.JWTSecret) < MinJWTSecretBytes:
		problems = append(problems, fmt.Errorf("JWT_SECRET must be at least %d bytes long", MinJWTSecretBytes))
	}
	// ADMIN_EMAIL alone promotes an existing account; a password without an email
	// is a mistake that would otherwise be ignored.
	if cfg.AdminEmail == "" && cfg.AdminPassword != "" {
		problems = append(problems, errors.New("ADMIN_PASSWORD is set but ADMIN_EMAIL is empty"))
	}
	for _, proxy := range cfg.TrustedProxies {
		if net.ParseIP(proxy) == nil {
			if _, _, err := net.ParseCIDR(proxy); err != nil {
				problems = append(problems, fmt.Errorf("TRUSTED_PROXIES: %q is not an IP address or CIDR", proxy))
			}
		}
	}
	return cfg, errors.Join(problems...)
}

// getlist splits a comma-separated variable and drops empty items.
func getlist(key string) []string {
	var out []string
	for _, item := range strings.Split(os.Getenv(key), ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

func getenv(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

// getbool returns fallback for an unset variable and an error for a value that
// strconv.ParseBool does not accept, so a typo never switches a protection off.
func getbool(key string, fallback bool) (bool, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return fallback, fmt.Errorf("%s must be true or false, got %q", key, raw)
	}
	return value, nil
}

// getchoice returns fallback for an unset variable and an error for a value that is not
// in allowed, whatever the case of its letters.
func getchoice(key, fallback string, allowed ...string) (string, error) {
	raw := getenv(key, fallback)
	value := strings.ToLower(raw)
	if !slices.Contains(allowed, value) {
		return fallback, fmt.Errorf("%s must be one of %s; got %q", key, strings.Join(allowed, ", "), raw)
	}
	return value, nil
}
