package api

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/auth"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/authz"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/input"
)

// SessionService signs people in and out; *auth.Sessions in production.
type SessionService interface {
	SignIn(ctx context.Context, email, password string, client auth.Client, previous string) (token string, expires time.Time, err error)
	Authenticate(ctx context.Context, token string) (auth.Session, error)
	SignOut(ctx context.Context, session auth.Session, client auth.Client) error
	ChangePassword(ctx context.Context, session auth.Session, current, next string, client auth.Client) (token string, expires time.Time, err error)
}

// passwordTimeout bounds checking or setting a password, which can wait for
// others to be finished.
const passwordTimeout = 10 * time.Second

type sessions struct {
	service SessionService
	setup   SetupService
	clients *clients
	logger  *slog.Logger
	secure  bool
}

type signInRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type passwordRequest struct {
	Current string `json:"current_password"`
	New     string `json:"new_password"`
}

type sessionAnswer struct {
	Person personAnswer `json:"person"`
	Roles  []roleAnswer `json:"roles"`
	// NeedsOrganisation: setup is not finished, so the interface shows the
	// organisation form and nothing else.
	NeedsOrganisation bool `json:"needs_organisation"`
}

type personAnswer struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type roleAnswer struct {
	Role       authz.Role `json:"role"`
	Department string     `json:"department_id,omitempty"`
}

func (s *sessions) routes(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/session", byMethod(map[string]http.HandlerFunc{
		http.MethodPost:   s.signIn,
		http.MethodGet:    s.signedIn(s.show),
		http.MethodDelete: s.signedIn(s.signOut),
	}))
	mux.HandleFunc("/api/v1/session/password", byMethod(map[string]http.HandlerFunc{
		http.MethodPut: s.ready(s.changePassword),
	}))
}

func (s *sessions) signIn(w http.ResponseWriter, r *http.Request) {
	var in signInRequest
	if !readJSON(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), passwordTimeout)
	defer cancel()
	token, expires, err := s.service.SignIn(ctx, in.Email, in.Password, s.clients.of(r), s.token(r))
	var tooMany auth.TooManyAttempts
	switch {
	case err == nil:
		http.SetCookie(w, s.cookie(token, expires))
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, auth.ErrWrongCredentials):
		writeProblem(w, r, http.StatusUnauthorized, "The email or the password is wrong.")
	case errors.As(err, &tooMany):
		writeTooMany(w, r, s.logger, tooMany.Wait)
	case errors.Is(err, context.DeadlineExceeded):
		writeBusy(w, r, s.logger)
	default:
		writeFailure(w, r, s.logger, err)
	}
}

func (s *sessions) show(w http.ResponseWriter, r *http.Request, session auth.Session) {
	needed, err := s.setup.NeedsOrganisation(r.Context())
	if err != nil {
		writeFailure(w, r, s.logger, err)
		return
	}
	answer := sessionAnswer{
		Person:            personAnswer{ID: authz.FormatID(session.Caller.ID), Name: session.Name, Email: session.Email},
		Roles:             []roleAnswer{},
		NeedsOrganisation: needed,
	}
	for _, g := range session.Caller.Grants {
		answer.Roles = append(answer.Roles, roleAnswer{Role: g.Role, Department: authz.FormatID(g.Department)})
	}
	writeJSON(w, r, answer)
}

func (s *sessions) changePassword(w http.ResponseWriter, r *http.Request, session auth.Session) {
	var in passwordRequest
	if !readJSON(w, r, &in) {
		return
	}
	invalid := input.Invalid{}
	if in.Current == "" {
		invalid["current_password"] = input.Required
	}
	input.Password(in.New, "new_password", invalid)
	if len(invalid) > 0 {
		writeInvalid(w, r, invalid)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), passwordTimeout)
	defer cancel()
	token, expires, err := s.service.ChangePassword(ctx, session, in.Current, in.New, s.clients.of(r))
	var tooMany auth.TooManyAttempts
	switch {
	case err == nil:
		http.SetCookie(w, s.cookie(token, expires))
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, auth.ErrWrongCredentials):
		// Not 401, which would mean that the person is no longer signed in.
		writeInvalid(w, r, input.Invalid{"current_password": input.Wrong})
	case errors.As(err, &tooMany):
		writeTooMany(w, r, s.logger, tooMany.Wait)
	case errors.Is(err, context.DeadlineExceeded):
		writeBusy(w, r, s.logger)
	default:
		writeFailure(w, r, s.logger, err)
	}
}

func (s *sessions) signOut(w http.ResponseWriter, r *http.Request, session auth.Session) {
	if err := s.service.SignOut(r.Context(), session, s.clients.of(r)); err != nil {
		writeFailure(w, r, s.logger, err)
		return
	}
	s.forget(w)
	w.WriteHeader(http.StatusNoContent)
}

// ready is what every route for signed-in people uses, except those of setup and
// of the session itself: until the organisation exists, nothing else opens.
func (s *sessions) ready(next func(http.ResponseWriter, *http.Request, auth.Session)) http.HandlerFunc {
	return s.signedIn(func(w http.ResponseWriter, r *http.Request, session auth.Session) {
		needed, err := s.setup.NeedsOrganisation(r.Context())
		switch {
		case err != nil:
			writeFailure(w, r, s.logger, err)
		case needed:
			writeProblem(w, r, http.StatusConflict, "Setup is not finished: describe the organisation first.")
		default:
			next(w, r, session)
		}
	})
}

// signedIn runs a handler for a signed-in person and answers 401 for anyone else.
func (s *sessions) signedIn(next func(http.ResponseWriter, *http.Request, auth.Session)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := s.token(r)
		session, err := s.service.Authenticate(r.Context(), token)
		if errors.Is(err, auth.ErrNotSignedIn) {
			if token != "" {
				s.forget(w)
			}
			writeProblem(w, r, http.StatusUnauthorized, "Sign in first.")
			return
		}
		if err != nil {
			writeFailure(w, r, s.logger, err)
			return
		}
		next(w, r, session)
	}
}

func (s *sessions) token(r *http.Request) string {
	cookie, err := r.Cookie(s.cookieName())
	if err != nil {
		return ""
	}
	return cookie.Value
}

// cookieName: browsers accept a __Host- cookie only over HTTPS and only from
// this very host, so another site on the same domain cannot plant one.
func (s *sessions) cookieName() string {
	if s.secure {
		return "__Host-mile_session"
	}
	return "mile_session" // development without HTTPS
}

func (s *sessions) cookie(token string, expires time.Time) *http.Cookie {
	return &http.Cookie{
		Name: s.cookieName(), Value: token, Path: "/", Expires: expires,
		HttpOnly: true, // no script can read it
		Secure:   s.secure,
		// Lax, not Strict: a link in an email must open MILE signed in.
		SameSite: http.SameSiteLaxMode,
	}
}

func (s *sessions) forget(w http.ResponseWriter) {
	cookie := s.cookie("", time.Time{})
	cookie.MaxAge = -1
	http.SetCookie(w, cookie)
}

func writeBusy(w http.ResponseWriter, r *http.Request, logger *slog.Logger) {
	logger.Warn("a password was not processed in time", "request_id", RequestID(r.Context()))
	w.Header().Set("Retry-After", "5")
	writeProblem(w, r, http.StatusServiceUnavailable, "The server is busy. Try again in a few seconds.")
}

func writeTooMany(w http.ResponseWriter, r *http.Request, logger *slog.Logger, wait time.Duration) {
	logger.Warn("too many wrong attempts", "request_id", RequestID(r.Context()))
	w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
	writeProblem(w, r, http.StatusTooManyRequests, "Too many wrong attempts. Try again later.")
}
