package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/setup"
)

// SetupService is first-run setup; *setup.Service in production.
type SetupService interface {
	NeedsAdministrator(ctx context.Context) (bool, error)
	SecretConfigured() bool
	CreateAdministrator(ctx context.Context, secret string, in setup.Administrator) error
}

type setupStatus struct {
	// Needed is true until the first account exists. What a signed-in
	// administrator has still to fill in is not told to strangers.
	Needed bool `json:"needed"`
	// SecretConfigured is false when the administrator has still to give the
	// server a setup secret. It is left out once the account exists.
	SecretConfigured *bool `json:"secret_configured,omitempty"`
}

type setupRequest struct {
	Secret string `json:"setup_secret"`
	setup.Administrator
}

func setupRoutes(mux *http.ServeMux, service SetupService, logger *slog.Logger) {
	mux.HandleFunc("/api/v1/setup", byMethod(map[string]http.HandlerFunc{
		http.MethodGet: func(w http.ResponseWriter, r *http.Request) {
			needed, err := service.NeedsAdministrator(r.Context())
			if err != nil {
				writeFailure(w, r, logger, err)
				return
			}
			status := setupStatus{Needed: needed}
			if needed {
				configured := service.SecretConfigured()
				status.SecretConfigured = &configured
			}
			writeJSON(w, r, status)
		},
		http.MethodPost: func(w http.ResponseWriter, r *http.Request) {
			var in setupRequest
			if !readJSON(w, r, &in) {
				return
			}
			err := service.CreateAdministrator(r.Context(), in.Secret, in.Administrator)
			var invalid setup.Invalid
			switch {
			case err == nil:
				logger.Info("first administrator created", "request_id", RequestID(r.Context()))
				w.WriteHeader(http.StatusNoContent)
			case errors.Is(err, setup.ErrDone):
				writeProblem(w, r, http.StatusConflict, "MILE already has its first administrator.")
			case errors.Is(err, setup.ErrNoSecret):
				writeProblem(w, r, http.StatusForbidden, "Setup needs a secret: start the server with MILE_SETUP_SECRET or MILE_SETUP_SECRET_FILE.")
			case errors.Is(err, setup.ErrWrongSecret):
				logger.Warn("first-run setup refused: wrong setup secret", "request_id", RequestID(r.Context()))
				writeProblem(w, r, http.StatusForbidden, "The setup secret is wrong.")
			case errors.As(err, &invalid):
				writeInvalid(w, r, invalid)
			default:
				writeFailure(w, r, logger, err)
			}
		},
	}))
}
