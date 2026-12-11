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

	"github.com/Milestones-Insights-Learning-Evidence/MILE/extension"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/api"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/config"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/observability"
)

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

// Run executes one command: serve (the default), version or help. It returns
// when the command is done, or for serve, when ctx is cancelled and the server
// has drained. Arguments are never echoed back, so a secret typed by mistake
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

	usage := "usage: " + Name + " [serve|version|help]"
	command := "serve"
	if len(args) > 0 {
		command = args[0]
	}
	if len(args) > 1 {
		return errors.New(usage)
	}
	switch command {
	case "help", "-h", "--help":
		_, err := fmt.Fprintf(stdout, "Usage: %s [serve|version|help]\n\nserve starts the HTTP runtime (default). Database, background work and UI arrive in later phases.\n", Name)
		return err
	case "version":
		_, err := fmt.Fprintf(stdout, "%s %s (%s)\n", Name, version, edition)
		return err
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
	handler, err := newHandler(api.Options{
		Logger:       logger,
		Metrics:      observability.NewMetrics(version, edition),
		MetricsToken: cfg.MetricsToken,
		MaxBodyBytes: cfg.MaxBodyBytes,
		Extension:    bridge,
	})
	if err != nil {
		return err
	}
	server := api.NewHTTPServer(cfg, handler, logger)
	listener, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	logger.Info("HTTP runtime listening", "address", listener.Addr().String(), "edition", edition, "version", version, "readiness_scope", "http-runtime")
	return api.Serve(ctx, server, listener, cfg.ShutdownTimeout, handler.BeginShutdown, logger)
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
