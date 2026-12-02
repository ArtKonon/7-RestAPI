// Command api runs the Libratrack server on PostgreSQL: it applies the migrations,
// then serves the JSON API, the HTML catalog and Swagger UI.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"libratrack/internal/app"
	"libratrack/internal/config"
	"libratrack/internal/repository"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("configuration: %v", err)
	}
	gin.SetMode(cfg.GinMode)

	if cfg.CookieSecret == "" {
		log.Println("warning: COOKIE_SECRET is empty: profile cookies are signed with a development key")
	}
	if !cfg.RequireAuthForWrites {
		log.Println("warning: REQUIRE_AUTH_FOR_WRITES=false: anyone can change the catalog without signing in")
	}

	if err := repository.RunMigrations(cfg.DatabaseURL, cfg.MigrationsPath); err != nil {
		log.Fatalf("run migrations: %v", err)
	}
	db, err := repository.NewDB(cfg.DatabaseURL, cfg.DBLogLevel)
	if err != nil {
		log.Fatalf("connect to database: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		log.Fatalf("connect to database: %v", err)
	}
	defer sqlDB.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if cfg.AdminEmail != "" {
		if err := app.EnsureAdmin(ctx, repository.NewUserRepository(db), cfg.AdminEmail, cfg.AdminPassword); err != nil {
			log.Fatalf("ensure admin account: %v", err)
		}
		log.Printf("admin account %s is ready", cfg.AdminEmail)
	}

	server := &http.Server{
		Addr: ":" + cfg.Port,
		Handler: app.NewRouterWithDB(db,
			app.WithAuthForWrites(cfg.RequireAuthForWrites),
			app.WithCookieSecret(cfg.CookieSecret),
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
			log.Fatalf("server: %v", err)
		}
	case <-ctx.Done():
		log.Println("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("shutdown: %v", err)
		}
	}
}
