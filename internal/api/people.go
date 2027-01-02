package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/auth"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/authz"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/input"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/people"
)

// PeopleService manages accounts and cohorts; *people.Service in production.
type PeopleService interface {
	Invite(ctx context.Context, caller authz.Caller, in people.Invitation) (people.Link, error)
	InviteAgain(ctx context.Context, caller authz.Caller, person authz.ID) (people.Link, error)
	Invited(ctx context.Context, token string) (people.Person, error)
	Join(ctx context.Context, token, password string) error
	ResetPassword(ctx context.Context, caller authz.Caller, person authz.ID) (people.Link, error)
	Resetting(ctx context.Context, token string) (people.Person, error)
	Reset(ctx context.Context, token, password string) error
	CreateCohort(ctx context.Context, caller authz.Caller, in people.NewCohort) (authz.ID, error)
	Cohorts(ctx context.Context, caller authz.Caller) ([]people.Cohort, error)
}

type linkAnswer struct {
	Person string `json:"person_id"`
	// Link is shown once: MILE keeps only a hash of its secret part.
	Link    string    `json:"link"`
	Expires time.Time `json:"expires_at"`
}

type ownerAnswer struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type cohortAnswer struct {
	ID         string `json:"id"`
	Department string `json:"department_id"`
	Name       string `json:"name"`
	StartsOn   string `json:"starts_on"`
	EndsOn     string `json:"ends_on"`
}

type choiceRequest struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}

// peopleRoutes: publicURL is where browsers reach MILE, for the links.
func peopleRoutes(mux *http.ServeMux, service PeopleService, s *sessions, publicURL string) {
	logger := s.logger
	// A browser does not send the part after # to any server, so the token stays
	// out of the logs of MILE and of every proxy.
	answerLink := func(w http.ResponseWriter, r *http.Request, page string, link people.Link, err error) {
		if err != nil {
			writeRefusal(w, r, logger, err)
			return
		}
		writeJSON(w, r, linkAnswer{
			Person: authz.FormatID(link.Person), Link: publicURL + page + "#" + link.Token, Expires: link.Expires.UTC(),
		})
	}

	mux.HandleFunc("/api/v1/invitations", byMethod(map[string]http.HandlerFunc{
		http.MethodPost: s.ready(func(w http.ResponseWriter, r *http.Request, session auth.Session) {
			var in people.Invitation
			if !readJSON(w, r, &in) {
				return
			}
			link, err := service.Invite(r.Context(), session.Caller, in)
			answerLink(w, r, "/join", link, err)
		}),
	}))
	// Each kind of link has a route that makes one for a person, and two for
	// whoever holds it. They are not signed in: the link is the proof.
	for _, kind := range []struct {
		issuePath, usePath, page string
		issue                    func(context.Context, authz.Caller, authz.ID) (people.Link, error)
		owner                    func(context.Context, string) (people.Person, error)
		use                      func(ctx context.Context, token, password string) error
	}{
		{"/api/v1/people/{id}/invitation", "/api/v1/join", "/join", service.InviteAgain, service.Invited, service.Join},
		{"/api/v1/people/{id}/password-reset", "/api/v1/reset", "/reset", service.ResetPassword, service.Resetting, service.Reset},
	} {
		mux.HandleFunc(kind.issuePath, byMethod(map[string]http.HandlerFunc{
			http.MethodPost: s.ready(func(w http.ResponseWriter, r *http.Request, session auth.Session) {
				person, ok := authz.ParseID(r.PathValue("id"))
				if !ok {
					writeRefusal(w, r, logger, authz.ErrNotFound)
					return
				}
				link, err := kind.issue(r.Context(), session.Caller, person)
				answerLink(w, r, kind.page, link, err)
			}),
		}))
		mux.HandleFunc(kind.usePath+"/owner", byMethod(map[string]http.HandlerFunc{
			http.MethodPost: func(w http.ResponseWriter, r *http.Request) {
				var in struct {
					Token string `json:"token"`
				}
				if !readJSON(w, r, &in) {
					return
				}
				person, err := kind.owner(r.Context(), in.Token)
				if err != nil {
					writeRefusal(w, r, logger, err)
					return
				}
				writeJSON(w, r, ownerAnswer{Name: person.Name, Email: person.Email})
			},
		}))
		mux.HandleFunc(kind.usePath, byMethod(map[string]http.HandlerFunc{
			http.MethodPost: func(w http.ResponseWriter, r *http.Request) {
				var in choiceRequest
				if !readJSON(w, r, &in) {
					return
				}
				ctx, cancel := context.WithTimeout(r.Context(), passwordTimeout)
				defer cancel()
				if err := kind.use(ctx, in.Token, in.Password); err != nil {
					writeRefusal(w, r, logger, err)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			},
		}))
	}

	mux.HandleFunc("/api/v1/cohorts", byMethod(map[string]http.HandlerFunc{
		http.MethodGet: s.ready(func(w http.ResponseWriter, r *http.Request, session auth.Session) {
			cohorts, err := service.Cohorts(r.Context(), session.Caller)
			if err != nil {
				writeRefusal(w, r, logger, err)
				return
			}
			answer := make([]cohortAnswer, len(cohorts))
			for i, c := range cohorts {
				answer[i] = cohortAnswer{
					ID: authz.FormatID(c.ID), Department: authz.FormatID(c.Department), Name: c.Name,
					StartsOn: c.StartsOn.Format(time.DateOnly), EndsOn: c.EndsOn.Format(time.DateOnly),
				}
			}
			writeJSON(w, r, map[string]any{"cohorts": answer})
		}),
		http.MethodPost: s.ready(func(w http.ResponseWriter, r *http.Request, session auth.Session) {
			var in people.NewCohort
			if !readJSON(w, r, &in) {
				return
			}
			cohort, err := service.CreateCohort(r.Context(), session.Caller, in)
			if err != nil {
				writeRefusal(w, r, logger, err)
				return
			}
			writeJSON(w, r, map[string]string{"id": authz.FormatID(cohort)})
		}),
	}))
}

// writeRefusal answers with what stopped a change.
func writeRefusal(w http.ResponseWriter, r *http.Request, logger *slog.Logger, err error) {
	var invalid input.Invalid
	switch {
	case errors.As(err, &invalid):
		writeInvalid(w, r, invalid)
	case errors.Is(err, authz.ErrForbidden):
		writeProblem(w, r, http.StatusForbidden, "You are not allowed to do this.")
	case errors.Is(err, authz.ErrNotFound):
		writeProblem(w, r, http.StatusNotFound, "There is no such record.")
	case errors.Is(err, people.ErrBadLink):
		writeProblem(w, r, http.StatusNotFound, "This link does not work: it was used, replaced or is too old. Ask for a new one.")
	case errors.Is(err, people.ErrNotWaiting):
		writeProblem(w, r, http.StatusConflict, "This person has already joined, or their account is deactivated.")
	case errors.Is(err, people.ErrNotJoined):
		writeProblem(w, r, http.StatusConflict, "This person has no password to reset: they have not joined yet, or their account is deactivated.")
	case errors.Is(err, context.DeadlineExceeded):
		writeBusy(w, r, logger)
	default:
		writeFailure(w, r, logger, err)
	}
}
