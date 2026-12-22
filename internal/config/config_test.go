package config

import (
	"strings"
	"testing"
)

const validSecret = "0123456789abcdef0123456789abcdef"

// setEnv sets every variable Load reads, so the result never depends on the shell.
func setEnv(t *testing.T, values map[string]string) {
	t.Helper()
	for _, key := range []string{
		"PORT", "DATABASE_URL", "MIGRATIONS_PATH", "DB_LOG_LEVEL", "JWT_SECRET",
		"REQUIRE_AUTH_FOR_WRITES", "GIN_MODE", "ADMIN_EMAIL", "ADMIN_PASSWORD", "TRUSTED_PROXIES",
	} {
		t.Setenv(key, values[key])
	}
}

func TestLoad_Defaults(t *testing.T) {
	setEnv(t, map[string]string{"JWT_SECRET": validSecret})

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Port != "8080" || cfg.DatabaseURL != DefaultDatabaseURL || cfg.MigrationsPath != "migrations" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.DBLogLevel != "info" || cfg.GinMode != "release" {
		t.Fatalf("DBLogLevel = %q, GinMode = %q; want info and release", cfg.DBLogLevel, cfg.GinMode)
	}
	if !cfg.RequireAuthForWrites {
		t.Fatal("catalog writes must be protected by default")
	}
}

func TestLoad_ReadsValues(t *testing.T) {
	setEnv(t, map[string]string{
		"PORT": "9090", "JWT_SECRET": validSecret,
		"REQUIRE_AUTH_FOR_WRITES": "false", "GIN_MODE": "DEBUG", "DB_LOG_LEVEL": "Warn",
		"ADMIN_EMAIL": " admin@example.com ", "TRUSTED_PROXIES": " 10.0.0.1, ,172.16.0.0/12 ",
	})

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Port != "9090" || cfg.AdminEmail != "admin@example.com" {
		t.Fatalf("values were not read or trimmed: %+v", cfg)
	}
	if cfg.RequireAuthForWrites {
		t.Fatal("REQUIRE_AUTH_FOR_WRITES=false must switch the protection off")
	}
	if cfg.GinMode != "debug" || cfg.DBLogLevel != "warn" {
		t.Fatalf("GinMode = %q, DBLogLevel = %q; want debug and warn", cfg.GinMode, cfg.DBLogLevel)
	}
	if len(cfg.TrustedProxies) != 2 || cfg.TrustedProxies[0] != "10.0.0.1" || cfg.TrustedProxies[1] != "172.16.0.0/12" {
		t.Fatalf("TrustedProxies = %q, want [10.0.0.1 172.16.0.0/12]", cfg.TrustedProxies)
	}
}

func TestLoad_RejectsUnsafeSettings(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{name: "missing JWT secret", env: map[string]string{}, want: "JWT_SECRET is required"},
		{name: "short JWT secret", env: map[string]string{"JWT_SECRET": "short"}, want: "at least 32 bytes"},
		{
			name: "typo in the protection flag",
			env:  map[string]string{"JWT_SECRET": validSecret, "REQUIRE_AUTH_FOR_WRITES": "flase"},
			want: "REQUIRE_AUTH_FOR_WRITES must be true or false",
		},
		{
			name: "admin password without email",
			env:  map[string]string{"JWT_SECRET": validSecret, "ADMIN_PASSWORD": "long-enough-password"},
			want: "ADMIN_EMAIL is empty",
		},
		{
			name: "proxy that is not an address",
			env:  map[string]string{"JWT_SECRET": validSecret, "TRUSTED_PROXIES": "10.0.0.1,proxy.local"},
			want: `"proxy.local" is not an IP address or CIDR`,
		},
		{
			name: "unknown log level",
			env:  map[string]string{"JWT_SECRET": validSecret, "DB_LOG_LEVEL": "debug"},
			want: `DB_LOG_LEVEL must be one of silent, error, warn, info; got "debug"`,
		},
		{
			name: "unknown gin mode",
			env:  map[string]string{"JWT_SECRET": validSecret, "GIN_MODE": "production"},
			want: `GIN_MODE must be one of debug, test, release; got "production"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setEnv(t, tt.env)
			cfg, err := Load()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Load error = %v, want it to contain %q", err, tt.want)
			}
			if !cfg.RequireAuthForWrites {
				t.Fatal("an invalid configuration must never switch the protection off")
			}
		})
	}
}
