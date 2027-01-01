// Package app is MILE's exported entry point. This repository's cmd/mile and
// the private Enterprise edition's main both call Main, so every edition
// starts, validates its configuration and shuts down the same way (ADR-06).
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/extension"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/api"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/auth"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/config"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/database"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/observability"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/people"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/setup"
)

// startupTimeout bounds connecting to the database and checking it before
// serve listens, or before migrate starts. A database that never answers then
// ends the process with an error, and the supervisor's restart policy retries.
const startupTimeout = 30 * time.Second

// Name is the product's command name, used in usage text and the version line.
//
// Environment variables (MILE_*) and metric names (mile_*) are written out in
// full where they are defined, so that a text search finds them. They are
// contracts with operators, and renaming them is a breaking change of its own.
const Name = "mile"

// Options describes one edition's executable.
type Options struct {
	// Version is the build version. Empty means "dev".
	Version string
	// Bridge is the edition's extension. Nil means the Community edition.
	Bridge extension.Bridge
}

// Main runs the command line in os.Args and exits the process with status 1
// if it fails. Call it from a main function and nowhere else.
func Main(options Options) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := Run(ctx, os.Args[1:], os.Stdout, os.Stderr, options)
	stop()
	if err != nil {
		observability.NewLogger(os.Stderr, slog.LevelInfo).Error("startup or server failed", "error", err)
		os.Exit(1)
	}
}

// Run executes one command: serve (the default), migrate, version or help. It
// returns when the command is done, or for serve, when ctx is cancelled and the
// server has drained. Arguments are never echoed back, so a secret typed by mistake
// cannot reach a log.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer, options Options) error {
	version := options.Version
	if version == "" {
		version = "dev"
	}
	bridge := options.Bridge
	if bridge == nil {
		bridge = extension.Community()
	}
	edition := bridge.Edition()
	if !validEdition(edition) {
		return errors.New("extension: Edition() must return 1 to 32 characters from a-z, 0-9 and '-'")
	}

	usage := "usage: " + Name + " [serve|migrate|version|help]"
	command := "serve"
	if len(args) > 0 {
		command = args[0]
	}
	if len(args) > 1 {
		return errors.New(usage)
	}
	switch command {
	case "help", "-h", "--help":
		_, err := fmt.Fprintf(stdout, "Usage: %s [serve|migrate|version|help]\n\n"+
			"serve    runs the server (the default). Needs MILE_DATABASE_URL, the application role.\n"+
			"migrate  brings the database schema up to date. Needs MILE_DATABASE_MIGRATOR_URL, the owner role.\n"+
			"version  prints the version and edition.\n", Name)
		return err
	case "version":
		_, err := fmt.Fprintf(stdout, "%s %s (%s)\n", Name, version, edition)
		return err
	case "migrate":
		return migrate(ctx, stderr)
	case "serve":
		// Continue below.
	default:
		return errors.New("unknown command; " + usage)
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	logger := observability.NewLogger(stderr, cfg.LogLevel)
	db, err := openDatabase(ctx, cfg, logger)
	if err != nil {
		return err
	}
	// Runs after Serve returns, so requests still draining keep their connections.
	defer db.Close()
	metrics := observability.NewMetrics(version, edition)
	if err := metrics.Register(db.Collectors()...); err != nil {
		return fmt.Errorf("register database metrics: %w", err)
	}
	firstRun := setup.New(db, cfg.SetupSecret)
	if err := reportSetup(ctx, firstRun, logger); err != nil {
		return err
	}
	handler, err := newHandler(api.Options{
		Logger:       logger,
		Metrics:      metrics,
		MetricsToken: cfg.MetricsToken,
		MaxBodyBytes: cfg.MaxBodyBytes,
		Extension:    bridge,
		Ready:        db.Ping,
		Setup:        firstRun,
		Sessions:     auth.NewSessions(db),
		People:       people.New(db),
		PublicURL:    publicURL(cfg),
		// Outside production MILE is often tried without HTTPS.
		SecureCookies:  cfg.Env == "production",
		TrustedProxies: cfg.TrustedProxies,
	})
	if err != nil {
		return err
	}
	server := api.NewHTTPServer(cfg, handler, logger)
	listener, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	logger.Info("HTTP runtime listening", "address", listener.Addr().String(), "edition", edition, "version", version, "readiness_scope", "database")
	return api.Serve(ctx, server, listener, cfg.ShutdownTimeout, handler.BeginShutdown, logger)
}

// publicURL is the address of MILE in a browser, which goes into invitation
// links. In production a reverse proxy serves it over HTTPS; elsewhere the browser
// reaches this process directly.
func publicURL(cfg config.Config) string {
	if cfg.Env == "production" {
		return "https://" + cfg.AppDomain
	}
	if _, _, err := net.SplitHostPort(cfg.AppDomain); err == nil {
		return "http://" + cfg.AppDomain
	}
	_, port, _ := net.SplitHostPort(cfg.HTTPAddr) // config checked it
	return "http://" + net.JoinHostPort(cfg.AppDomain, port)
}

// openDatabase connects as the application role and refuses to continue unless
// the connection really is that role and the schema matches this build.
func openDatabase(ctx context.Context, cfg config.Config, logger *slog.Logger) (*database.DB, error) {
	if err := checkDatabaseTLS(cfg.Env, "MILE_DATABASE_URL", cfg.DatabaseURL, cfg.DatabaseAllowInsecure, logger); err != nil {
		return nil, err
	}
	startCtx, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()
	db, err := database.Open(startCtx, cfg.DatabaseURL, database.PoolOptions{MaxConns: cfg.DatabaseMaxConns})
	if err != nil {
		return nil, err
	}
	role, err := database.InspectRole(startCtx, db.Pool())
	if err == nil {
		err = database.CheckRuntimeRole(role)
	}
	if err == nil {
		err = database.CheckSchema(startCtx, db.Pool())
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	logger.Info("database connected", "role", role.User, "server_version", role.ServerVersion, "max_connections", cfg.DatabaseMaxConns)
	return db, nil
}

// reportSetup tells the operator, at each start, what creating the first account
// needs from them. It never logs the secret.
func reportSetup(ctx context.Context, s *setup.Service, logger *slog.Logger) error {
	needed, err := s.NeedsAdministrator(ctx)
	switch {
	case err != nil:
		return err
	case needed && !s.SecretConfigured():
		logger.Warn("MILE has no administrator yet, and creating one needs a secret: set MILE_SETUP_SECRET or MILE_SETUP_SECRET_FILE " +
			"(generate one with: openssl rand -hex 32) and start the server again")
	case needed:
		logger.Info("MILE is waiting for its first administrator")
	case s.SecretConfigured():
		logger.Info("MILE has its first administrator; MILE_SETUP_SECRET is no longer used and can be removed")
	}
	return nil
}

// checkDatabaseTLS refuses, in production, a database connection that does not
// verify the server's identity, before any password is sent. The administrator
// can accept the risk with MILE_DATABASE_ALLOW_INSECURE; each start then logs it.
func checkDatabaseTLS(env, setting, url string, allowInsecure bool, logger *slog.Logger) error {
	if env != "production" {
		return nil
	}
	err := database.CheckVerifiedTLS(url)
	if err == nil {
		return nil
	}
	if allowInsecure {
		logger.Warn("database server not verified; accepted by MILE_DATABASE_ALLOW_INSECURE=true", "setting", setting, "reason", err.Error())
		return nil
	}
	return fmt.Errorf("%s: %w; in production, use sslmode=verify-full, with sslrootcert naming your certificate authority's file, "+
		"or accept the risk with MILE_DATABASE_ALLOW_INSECURE=true", setting, err)
}

// migrate applies pending schema migrations as the owner role. It reads only
// its own settings, so the server's HTTP settings cannot stop it.
func migrate(ctx context.Context, stderr io.Writer) error {
	cfg, err := config.LoadMigrate()
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	logger := observability.NewLogger(stderr, cfg.LogLevel)
	if err := checkDatabaseTLS(cfg.Env, "MILE_DATABASE_MIGRATOR_URL", cfg.DatabaseURL, cfg.DatabaseAllowInsecure, logger); err != nil {
		return err
	}
	connectCtx, cancel := context.WithTimeout(ctx, startupTimeout)
	conn, err := database.Connect(connectCtx, cfg.DatabaseURL)
	cancel()
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	version, applied, err := database.Migrate(ctx, conn, logger)
	if err != nil {
		return err
	}
	logger.Info("schema up to date", "version", version, "applied", applied)
	return nil
}

// newHandler builds the HTTP handler. http.ServeMux panics when two routes
// conflict; an extension can cause that by registering a core route such as
// /healthz, so the panic is turned into a start-up error.
func newHandler(options api.Options) (handler *api.App, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("registering HTTP routes: %v", recovered)
		}
	}()
	return api.New(options), nil
}

// validEdition reports whether name is 1 to 32 characters from a-z, 0-9 and
// '-', which keeps the edition metric label short and fixed.
func validEdition(name string) bool {
	if len(name) == 0 || len(name) > 32 {
		return false
	}
	for _, c := range name {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}
