package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/caigq99/SubForge/internal/adminauth"
	"github.com/caigq99/SubForge/internal/api"
	"github.com/caigq99/SubForge/internal/config"
	"github.com/caigq99/SubForge/internal/logging"
	"github.com/caigq99/SubForge/internal/storage"
	"github.com/caigq99/SubForge/internal/version"
)

func main() {
	os.Exit(run())
}

func run() int {
	showVersion := flag.Bool("version", false, "print the application version")
	flag.Parse()
	if *showVersion {
		fmt.Println(version.Version)
		return 0
	}

	logger, _ := logging.New("info", os.Stderr)
	slog.SetDefault(logger)

	cfg, err := config.Load()
	if err != nil {
		slog.Error("invalid configuration", "error", err)
		return 1
	}
	logger, err = logging.New(cfg.LogLevel, os.Stderr)
	if err != nil {
		slog.Error("invalid log level", "error", err)
		return 1
	}
	slog.SetDefault(logger)

	db, err := storage.Open(filepath.Join(cfg.DataDir, "subforge.db"))
	if err != nil {
		slog.Error("database initialization failed", "error", err)
		return 1
	}
	defer func() {
		if err := db.Close(); err != nil {
			slog.Error("database close failed", "error", err)
		}
	}()

	if err := storage.Migrate(context.Background(), db, storage.DefaultMigrations); err != nil {
		slog.Error("database migration failed", "error", err)
		return 1
	}
	passwords := adminauth.New(db)
	configured, err := passwords.IsSet(context.Background())
	if err != nil {
		slog.Error("administrator configuration check failed", "error", err)
		return 1
	}
	if !configured {
		if cfg.AdminBootstrapPassword == "" {
			slog.Error("administrator is not initialized; set SUBFORGE_ADMIN_PASSWORD for the first startup")
			return 1
		}
		if err := passwords.SetInitial(context.Background(), cfg.AdminBootstrapPassword); err != nil {
			slog.Error("administrator initialization failed", "error", err)
			return 1
		}
	}
	server := &http.Server{
		Addr: cfg.ListenAddr,
		Handler: api.NewHandlerWithDepsAndAuth(version.Version, map[string]api.ReadinessCheck{
			"database": func(ctx context.Context) error { return storage.Ping(ctx, db) },
		}, db, api.AuthOptions{Enabled: true, SecureCookies: cfg.SecureCookies}),
		ReadHeaderTimeout: 5 * time.Second,
	}

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(shutdown)

	go func() {
		<-shutdown
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			slog.Error("HTTP server shutdown failed", "error", err)
		}
	}()

	slog.Info("SubForge HTTP server listening", "addr", server.Addr, "version", version.Version)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		slog.Error("HTTP server failed", "error", err)
		return 1
	}
	return 0
}
