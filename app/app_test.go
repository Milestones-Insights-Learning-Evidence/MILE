package app

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/api"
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
