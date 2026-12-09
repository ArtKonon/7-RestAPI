// Command api runs the Libratrack server on PostgreSQL: it applies the migrations,
// then serves the JSON API, the HTML catalog and Swagger UI.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"

	"libratrack/internal/app"
	"libratrack/internal/config"
	"libratrack/internal/repository"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// run starts the server and blocks until it stops. Returning an error instead of
// calling log.Fatal lets the deferred calls close the database pool.
func run() error {
	// Read .env from the working directory. Variables already set in the
	// environment win, and a missing file is fine (for example in production).
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read .env: %w", err)
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	gin.SetMode(cfg.GinMode)

	if !cfg.RequireAuthForWrites {
		log.Println("warning: REQUIRE_AUTH_FOR_WRITES=false: anyone can change the catalog without signing in")
	}

	if err := repository.RunMigrations(cfg.DatabaseURL, cfg.MigrationsPath); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	db, err := repository.NewDB(cfg.DatabaseURL, cfg.DBLogLevel)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer sqlDB.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if cfg.AdminEmail != "" {
		err := app.EnsureAdmin(ctx, repository.NewUserRepository(db), cfg.AdminEmail, cfg.AdminPassword)
		if err != nil {
			return fmt.Errorf("ensure admin account: %w", err)
		}
		log.Printf("admin account %s is ready", cfg.AdminEmail)
	}

	server := &http.Server{
		Addr: ":" + cfg.Port,
		Handler: app.NewRouterWithDB(db,
			app.WithAuthForWrites(cfg.RequireAuthForWrites),
			app.WithTrustedProxies(cfg.TrustedProxies),
		),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		log.Printf("listening on %s", server.Addr)
		serverErr <- server.ListenAndServe()
	}()

	select {
	case err := <-serverErr:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("server: %w", err)
		}
		return nil
	case <-ctx.Done():
		log.Println("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown: %w", err)
		}
		return nil
	}
}
