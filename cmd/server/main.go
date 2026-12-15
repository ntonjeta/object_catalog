package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"biblio-oggetto/internal/app"
	"biblio-oggetto/internal/domain"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if err := configureLogging(os.Stderr, os.Getenv("LOG_LEVEL")); err != nil {
		return err
	}
	if len(args) == 0 {
		return runServe()
	}
	switch args[0] {
	case "serve":
		return runServe()
	case "create-admin":
		return runCreateAdmin(args[1:])
	default:
		return fmt.Errorf("unknown command %q (expected serve or create-admin)", args[0])
	}
}

// configureLogging makes a text slog logger on w the process default. Empty
// level means info; accepted levels are debug, info, warn and error.
func configureLogging(w io.Writer, rawLevel string) error {
	level, err := parseLogLevel(rawLevel)
	if err != nil {
		return err
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: level})))
	return nil
}

func parseLogLevel(raw string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("parse LOG_LEVEL: unknown level %q (expected debug, info, warn or error)", raw)
	}
}

func runCreateAdmin(args []string) error {
	flags := flag.NewFlagSet("create-admin", flag.ContinueOnError)
	email := flags.String("email", "", "administrator email address")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *email == "" {
		return errors.New("create-admin: -email is required")
	}
	password := os.Getenv("ADMIN_PASSWORD")
	if password == "" {
		return errors.New("create-admin: ADMIN_PASSWORD environment variable is required")
	}

	cfg, err := configFromEnv()
	if err != nil {
		return err
	}
	ctx := context.Background()
	application, err := app.New(ctx, cfg)
	if err != nil {
		return err
	}
	defer application.Close()

	slog.Info("creating admin", "command", "create-admin")
	user, err := application.CreateAdmin(ctx, *email, password)
	if err != nil {
		if errors.Is(err, domain.ErrConflict) {
			return fmt.Errorf("admin %s already exists", *email)
		}
		return err
	}
	fmt.Printf("admin created: %s\n", user.Email)
	return nil
}

func runServe() error {
	cfg, err := configFromEnv()
	if err != nil {
		return err
	}
	addr := envOrDefault("ADDR", ":8080")

	ctx := context.Background()
	application, err := app.New(ctx, cfg)
	if err != nil {
		return err
	}
	defer application.Close()

	server := &http.Server{
		Addr:              addr,
		Handler:           application.Handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(shutdown)

	go func() {
		<-shutdown
		slog.Info("shutdown requested", "timeout", 10*time.Second)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			slog.Error("shutdown failed", "error", err)
		}
	}()

	slog.Info("listening", "addr", addr, "db_path", cfg.DBPath, "upload_dir", cfg.UploadDir,
		"session_ttl", cfg.SessionTTL, "cookie_secure", cfg.CookieSecure)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	slog.Info("server stopped")
	return nil
}

func configFromEnv() (app.Config, error) {
	cfg := app.Config{
		DBPath:       envOrDefault("DB_PATH", "catalog.db"),
		SessionTTL:   24 * time.Hour,
		CookieSecure: false,
		UploadDir:    envOrDefault("UPLOAD_DIR", "./static"),
	}
	if raw := os.Getenv("SESSION_TTL"); raw != "" {
		ttl, err := time.ParseDuration(raw)
		if err != nil {
			return app.Config{}, fmt.Errorf("parse SESSION_TTL: %w", err)
		}
		if ttl <= 0 {
			return app.Config{}, errors.New("SESSION_TTL must be positive")
		}
		cfg.SessionTTL = ttl
	}
	if raw := os.Getenv("COOKIE_SECURE"); raw != "" {
		secure, err := strconv.ParseBool(raw)
		if err != nil {
			return app.Config{}, fmt.Errorf("parse COOKIE_SECURE: %w", err)
		}
		cfg.CookieSecure = secure
	}
	return cfg, nil
}

func envOrDefault(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
