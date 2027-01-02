// Package setup makes a new installation ready, in two steps that each happen
// once (plan Phase 3). First the person who installed MILE proves it with the
// setup secret and creates their account. Then, signed in, they describe their
// organisation; until they have, there is nothing else to do in MILE.
package setup

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/auth"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/authz"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/database"
	queries "github.com/Milestones-Insights-Learning-Evidence/MILE/internal/db"
)

var (
	// ErrDone means this step has already happened. It never becomes undone.
	ErrDone = errors.New("this setup step is already done")
	// ErrNoSecret means the server was started without a setup secret.
	ErrNoSecret = errors.New("no setup secret is configured")
	// ErrWrongSecret means the caller does not know the setup secret.
	ErrWrongSecret = errors.New("the setup secret is wrong")
)

// Service runs first-run setup.
type Service struct {
	db     *database.DB
	secret string
	// Each saves a query once its step is done.
	hasAdministrator, hasOrganisation atomic.Bool
}

// New returns the service. An empty secret means that no first account can be
// created: a fresh server must not hand itself to whoever finds it first.
func New(db *database.DB, secret string) *Service { return &Service{db: db, secret: secret} }

// SecretConfigured reports whether the server has a setup secret.
func (s *Service) SecretConfigured() bool { return s.secret != "" }

// NeedsAdministrator reports whether the first account has still to be created.
func (s *Service) NeedsAdministrator(ctx context.Context) (bool, error) {
	return needs(ctx, &s.hasAdministrator, queries.New(s.db.Pool()).IsClaimed)
}

// NeedsOrganisation reports whether the organisation has still to be described.
func (s *Service) NeedsOrganisation(ctx context.Context) (bool, error) {
	return needs(ctx, &s.hasOrganisation, queries.New(s.db.Pool()).HasOrganisation)
}

func needs(ctx context.Context, done *atomic.Bool, check func(context.Context) (bool, error)) (bool, error) {
	if done.Load() {
		return false, nil
	}
	exists, err := check(ctx)
	if err != nil {
		return false, fmt.Errorf("check what setup still needs: %w", err)
	}
	if exists {
		done.Store(true)
	}
	return !exists, nil
}

// CreateAdministrator creates the first account, as the system administrator.
// Of two attempts at once one gets ErrDone, and a failure leaves nothing behind.
// Input that cannot be used is returned as an input.Invalid.
func (s *Service) CreateAdministrator(ctx context.Context, secret string, in Administrator) error {
	needed, err := s.NeedsAdministrator(ctx)
	if err != nil {
		return err
	}
	if !needed {
		return ErrDone
	}
	if s.secret == "" {
		return ErrNoSecret
	}
	want, got := sha256.Sum256([]byte(s.secret)), sha256.Sum256([]byte(secret))
	if subtle.ConstantTimeCompare(want[:], got[:]) != 1 {
		return ErrWrongSecret
	}
	in, invalid := in.clean()
	if len(invalid) > 0 {
		return invalid
	}
	hash, err := auth.HashPassword(ctx, in.Password)
	if err != nil {
		return fmt.Errorf("hash the password: %w", err)
	}
	return s.once(ctx, &s.hasAdministrator, func(q *queries.Queries) error {
		installation, err := q.CreateInstallation(ctx)
		if err != nil {
			return err
		}
		person, err := q.CreateUser(ctx, queries.CreateUserParams{
			DisplayName:  in.Name,
			Email:        in.Email,
			PasswordHash: pgtype.Text{String: hash, Valid: true},
		})
		if err != nil {
			return err
		}
		if err := q.GrantRole(ctx, queries.GrantRoleParams{UserID: person, Role: queries.GrantedRoleSystemAdmin}); err != nil {
			return err
		}
		return record(ctx, q, person, "installation", installation)
	})
}

// CreateOrganisation describes the organisation and creates its department. The
// caller also becomes that department's HR and department administrator (PM-5):
// those roles belong to a department, so they cannot be given any earlier.
func (s *Service) CreateOrganisation(ctx context.Context, caller authz.Caller, in Organisation) error {
	if err := authz.Check(caller, authz.SettingsSystem, authz.Record{}); err != nil {
		return err
	}
	needed, err := s.NeedsOrganisation(ctx)
	if err != nil {
		return err
	}
	if !needed {
		return ErrDone
	}
	in, invalid := in.clean()
	if len(invalid) > 0 {
		return invalid
	}
	days := make([]int16, len(in.WorkingDays))
	for i, day := range in.WorkingDays {
		days[i] = int16(day)
	}
	person := pgtype.UUID{Bytes: caller.ID, Valid: true}
	return s.once(ctx, &s.hasOrganisation, func(q *queries.Queries) error {
		organisation, err := q.CreateOrganisation(ctx, in.Name)
		if err != nil {
			return err
		}
		department, err := q.CreateDepartment(ctx, queries.CreateDepartmentParams{OrganisationID: organisation, Name: in.Department})
		if err != nil {
			return err
		}
		if err := q.SetCalendar(ctx, queries.SetCalendarParams{TimeZone: in.TimeZone, WorkingDays: days}); err != nil {
			return err
		}
		for _, role := range []queries.GrantedRole{queries.GrantedRoleHrAdmin, queries.GrantedRoleDepartmentAdmin} {
			if err := q.GrantRole(ctx, queries.GrantRoleParams{UserID: person, Role: role, DepartmentID: department}); err != nil {
				return err
			}
		}
		return record(ctx, q, person, "organisation", organisation)
	})
}

// once runs a step in one transaction. A step starts by inserting a row that can
// exist only once, so finding no row means that another attempt got there first.
func (s *Service) once(ctx context.Context, done *atomic.Bool, step func(*queries.Queries) error) error {
	err := s.db.InTx(ctx, pgx.TxOptions{}, func(tx pgx.Tx) error { return step(queries.New(tx)) })
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("set up the installation: %w", err)
	}
	done.Store(true)
	if err != nil {
		return ErrDone
	}
	return nil
}

func record(ctx context.Context, q *queries.Queries, person pgtype.UUID, kind string, target pgtype.UUID) error {
	return q.RecordAudit(ctx, queries.RecordAuditParams{
		ActorUserID: person,
		Action:      "installation.setup",
		TargetKind:  pgtype.Text{String: kind, Valid: true},
		TargetID:    target,
		Outcome:     "ok",
	})
}
