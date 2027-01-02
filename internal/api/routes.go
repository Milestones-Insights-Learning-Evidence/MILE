package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/extension"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/observability"
)

type Options struct {
	Logger       *slog.Logger
	Metrics      *observability.Metrics
	MetricsToken string
	MaxBodyBytes int64
	Extension    extension.Bridge
	// Ready reports whether the database answers. Nil means readiness covers
	// the HTTP runtime only, as in tests that run without a database.
	Ready func(context.Context) error
	// Setup is first-run setup, Sessions signs people in, and People manages
	// accounts. Nil leaves their routes out, as in tests that run without a
	// database.
	Setup    SetupService
	Sessions SessionService
	People   PeopleService
	// PublicURL is where browsers reach MILE, such as https://mile.example.org.
	PublicURL string
	// SecureCookies is true when browsers reach MILE over HTTPS.
	SecureCookies bool
	// TrustedProxies are the reverse proxies whose word on the client's address
	// is believed.
	TrustedProxies []netip.Prefix
}

// readyTimeout bounds the readiness check, so a database that hangs makes
// /readyz fail quickly instead of holding the probe open.
const readyTimeout = 2 * time.Second

type App struct {
	handler  http.Handler
	draining atomic.Bool
}

func New(options Options) *App {
	a := &App{}
	mux := http.NewServeMux()
	// Extension routes go first; a conflicting core route then panics, and
	// app turns that panic into a start-up error.
	if options.Extension != nil {
		options.Extension.RegisterRoutes(mux)
	}
	mux.HandleFunc("/healthz", getOnly(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, r, map[string]string{"status": "ok"})
	}))
	mux.HandleFunc("/readyz", getOnly(func(w http.ResponseWriter, r *http.Request) {
		if a.draining.Load() {
			writeProblem(w, r, http.StatusServiceUnavailable, "The service is draining requests.")
			return
		}
		if options.Ready == nil {
			writeJSON(w, r, map[string]string{"status": "ready", "scope": "http-runtime"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
		defer cancel()
		if err := options.Ready(ctx); err != nil {
			// The cause goes to the log; the probe learns only that the database is down.
			options.Logger.Warn("readiness check failed", "error", err)
			writeProblem(w, r, http.StatusServiceUnavailable, "The database is not reachable.")
			return
		}
		writeJSON(w, r, map[string]string{"status": "ready", "scope": "database"})
	}))
	mux.HandleFunc("/metrics", getOnly(authorizeMetrics(options.MetricsToken, options.Metrics.Handler())))
	if options.Setup != nil && options.Sessions != nil {
		from := &clients{proxies: options.TrustedProxies, logger: options.Logger}
		s := &sessions{service: options.Sessions, setup: options.Setup, clients: from, logger: options.Logger, secure: options.SecureCookies}
		s.routes(mux)
		setupRoutes(mux, options.Setup, s)
		if options.People != nil {
			peopleRoutes(mux, options.People, s, options.PublicURL)
		}
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeProblem(w, r, http.StatusNotFound, "No route matches this request.")
	})
	a.handler = middleware(options, mux)
	return a
}

func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) { a.handler.ServeHTTP(w, r) }

func (a *App) BeginShutdown() { a.draining.Store(true) }

func getOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeProblem(w, r, http.StatusMethodNotAllowed, "This route accepts GET and HEAD.")
			return
		}
		next.ServeHTTP(w, r)
	}
}

func authorizeMetrics(token string, next http.Handler) http.HandlerFunc {
	expected := sha256.Sum256([]byte(token))
	return func(w http.ResponseWriter, r *http.Request) {
		if token == "" {
			host, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil || !net.ParseIP(host).IsLoopback() {
				writeProblem(w, r, http.StatusForbidden, "Metrics require a configured access token for remote clients.")
				return
			}
		} else {
			scheme, credentials, found := strings.Cut(r.Header.Get("Authorization"), " ")
			actual := sha256.Sum256([]byte(credentials))
			if !found || !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare(expected[:], actual[:]) != 1 {
				w.Header().Set("WWW-Authenticate", `Bearer realm="metrics"`)
				writeProblem(w, r, http.StatusUnauthorized, "A valid metrics access token is required.")
				return
			}
		}
		next.ServeHTTP(w, r)
	}
}

func writeJSON(w http.ResponseWriter, r *http.Request, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_ = json.NewEncoder(w).Encode(value)
	}
}
