package app

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/api"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/config"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/observability"
)

// stubBridge is an extension with a configurable edition and one route.
type stubBridge struct {
	edition string
	pattern string
}

func (b stubBridge) Edition() string   { return b.edition }
func (stubBridge) Enabled(string) bool { return false }
func (b stubBridge) RegisterRoutes(mux *http.ServeMux) {
	if b.pattern != "" {
		mux.HandleFunc(b.pattern, func(http.ResponseWriter, *http.Request) {})
	}
}

func TestCommandsDoNotLoadConfigOrEchoUnknownInput(t *testing.T) {
	t.Setenv("MILE_HTTP_READ_TIMEOUT_SEC", "malformed")
	for _, command := range []string{"help", "version"} {
		var out bytes.Buffer
		if err := Run(context.Background(), []string{command}, &out, io.Discard, Options{}); err != nil || !strings.Contains(out.String(), Name) {
			t.Fatalf("%s: output=%q err=%v", command, out.String(), err)
		}
	}
	err := Run(context.Background(), []string{"private-secret-argument"}, io.Discard, io.Discard, Options{})
	if err == nil || strings.Contains(err.Error(), "private-secret-argument") || !strings.Contains(err.Error(), Name) {
		t.Fatalf("unknown command error leaked input or missed usage: %v", err)
	}
}

func TestServeRejectsInvalidConfigurationBeforeListening(t *testing.T) {
	t.Setenv("MILE_HTTP_READ_TIMEOUT_SEC", "malformed-private-value")
	err := Run(context.Background(), []string{"serve"}, io.Discard, io.Discard, Options{})
	if err == nil || !strings.Contains(err.Error(), "configuration") || strings.Contains(err.Error(), "malformed-private-value") {
		t.Fatalf("expected sanitized configuration error: %v", err)
	}
}

func TestVersionNamesTheEdition(t *testing.T) {
	for _, tc := range []struct {
		name    string
		options Options
		want    string
	}{
		{"defaults", Options{}, "mile dev (community)\n"},
		{"extension", Options{Version: "1.2.3", Bridge: stubBridge{edition: "enterprise"}}, "mile 1.2.3 (enterprise)\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := Run(context.Background(), []string{"version"}, &out, io.Discard, tc.options); err != nil {
				t.Fatal(err)
			}
			if out.String() != tc.want {
				t.Fatalf("version output = %q; want %q", out.String(), tc.want)
			}
		})
	}
}

func TestRejectsAnEditionThatIsNotAShortFixedWord(t *testing.T) {
	for _, edition := range []string{"", "Enterprise", "enterprise edition", "ent_1", strings.Repeat("a", 33)} {
		err := Run(context.Background(), []string{"version"}, io.Discard, io.Discard, Options{Bridge: stubBridge{edition: edition}})
		if err == nil || !strings.Contains(err.Error(), "Edition()") {
			t.Errorf("edition %q: err = %v; want an Edition() error", edition, err)
		}
	}
}

func TestRouteConflictIsAStartupErrorNotAPanic(t *testing.T) {
	options := api.Options{
		Logger:    observability.NewLogger(io.Discard, 0),
		Metrics:   observability.NewMetrics("test", "community"),
		Extension: stubBridge{edition: "conflict", pattern: "/healthz"},
	}
	if _, err := newHandler(options); err == nil || !strings.Contains(err.Error(), "registering HTTP routes") {
		t.Fatalf("err = %v; want a route registration error", err)
	}
	options.Extension = stubBridge{edition: "extra", pattern: "GET /extra"}
	if _, err := newHandler(options); err != nil {
		t.Fatalf("a route that does not conflict must register: %v", err)
	}
}

// unsetenv removes an environment variable for the rest of the test and
// restores it afterwards, so these tests pass where a database is configured.
func unsetenv(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		t.Setenv(name, "") // records the old value for restoring
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
}

func TestHelpListsEveryCommand(t *testing.T) {
	var out bytes.Buffer
	if err := Run(context.Background(), []string{"help"}, &out, io.Discard, Options{}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"serve", "migrate", "version", "MILE_DATABASE_URL", "MILE_DATABASE_MIGRATOR_URL"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("help does not mention %s:\n%s", want, out.String())
		}
	}
}

func TestMigrateRequiresTheMigratorURL(t *testing.T) {
	unsetenv(t, "MILE_DATABASE_MIGRATOR_URL", "MILE_DATABASE_MIGRATOR_URL_FILE")
	// The application role's URL must not be used instead.
	t.Setenv("MILE_DATABASE_URL", "postgres://mile_app:secret@127.0.0.1:1/mile")
	err := Run(context.Background(), []string{"migrate"}, io.Discard, io.Discard, Options{})
	if err == nil || !strings.Contains(err.Error(), "configuration") ||
		!strings.Contains(err.Error(), "MILE_DATABASE_MIGRATOR_URL or MILE_DATABASE_MIGRATOR_URL_FILE is required") ||
		!strings.Contains(err.Error(), "mile_migrator") {
		t.Fatalf("err = %v; want a configuration error naming MILE_DATABASE_MIGRATOR_URL", err)
	}
}

func TestServeRequiresTheDatabaseURL(t *testing.T) {
	unsetenv(t, "MILE_DATABASE_URL", "MILE_DATABASE_URL_FILE")
	err := Run(context.Background(), []string{"serve"}, io.Discard, io.Discard, Options{})
	if err == nil || !strings.Contains(err.Error(), "configuration") ||
		!strings.Contains(err.Error(), "MILE_DATABASE_URL or MILE_DATABASE_URL_FILE is required") ||
		!strings.Contains(err.Error(), "mile_app") {
		t.Fatalf("err = %v; want a configuration error naming MILE_DATABASE_URL", err)
	}
}

// In production both commands refuse a server they cannot verify, before they
// send a password. The address never answers, so a refusal that came only after
// connecting would show as a different error.
func TestProductionRequiresAVerifiedDatabaseServer(t *testing.T) {
	unsetenv(t, "PGSSLMODE", "PGSSLROOTCERT", "MILE_DATABASE_URL_FILE", "MILE_DATABASE_MIGRATOR_URL_FILE", "MILE_DATABASE_ALLOW_INSECURE")
	t.Setenv("MILE_ENV", "production")
	t.Setenv("MILE_APP_DOMAIN", "mile.example.org")
	t.Setenv("MILE_METRICS_TOKEN", strings.Repeat("x", 32))
	for command, setting := range map[string]string{"serve": "MILE_DATABASE_URL", "migrate": "MILE_DATABASE_MIGRATOR_URL"} {
		t.Setenv(setting, "postgres://mile:private-secret@db.invalid/mile?sslmode=require")
		err := Run(context.Background(), []string{command}, io.Discard, io.Discard, Options{})
		if err == nil || strings.Contains(err.Error(), "private-secret") {
			t.Fatalf("%s: err = %v; want a refusal without the password", command, err)
		}
		for _, want := range []string{setting + ":", "sslmode=verify-full", "MILE_DATABASE_ALLOW_INSECURE=true"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: error %q does not say %q", command, err, want)
			}
		}
	}
}

func TestAcceptedInsecureDatabaseIsLogged(t *testing.T) {
	unsetenv(t, "PGSSLMODE", "PGSSLROOTCERT")
	const url = "postgres://mile:private-secret@db.invalid/mile?sslmode=require"
	var log bytes.Buffer
	logger := observability.NewLogger(&log, 0)
	if err := checkDatabaseTLS("production", "MILE_DATABASE_URL", url, true, logger); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), `"level":"WARN"`) || !strings.Contains(log.String(), "MILE_DATABASE_ALLOW_INSECURE") || strings.Contains(log.String(), "private-secret") {
		t.Errorf("log = %s; want a warning without the password", log.String())
	}
	log.Reset()
	if err := checkDatabaseTLS("development", "MILE_DATABASE_URL", url, false, logger); err != nil || log.Len() != 0 {
		t.Errorf("development: err %v, log %q; want neither", err, log.String())
	}
}

func TestPublicURL(t *testing.T) {
	for _, tc := range []struct{ env, domain, address, want string }{
		{"production", "mile.example.org", "0.0.0.0:8000", "https://mile.example.org"},
		{"production", "mile.example.org:8443", "0.0.0.0:8000", "https://mile.example.org:8443"},
		{"development", "localhost", "127.0.0.1:8000", "http://localhost:8000"},
		{"development", "localhost:9000", "0.0.0.0:8000", "http://localhost:9000"},
	} {
		if got := publicURL(config.Config{Env: tc.env, AppDomain: tc.domain, HTTPAddr: tc.address}); got != tc.want {
			t.Errorf("%s, %s, %s: %s; want %s", tc.env, tc.domain, tc.address, got, tc.want)
		}
	}
}
