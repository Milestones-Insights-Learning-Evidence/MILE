// Package people manages who has an account and who is an intern in which
// cohort (plan Phase 3). Nobody can sign themselves up: an account starts with an
// invitation.
package people

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/auth"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/authz"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/database"
	queries "github.com/Milestones-Insights-Learning-Evidence/MILE/internal/db"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/input"
)

var (
	// ErrBadLink means the link was used, replaced or never existed, or that it
	// is too old. It does not say which.
	ErrBadLink = errors.New("the link does not work")
	// ErrNotWaiting means the person cannot be invited again: they have already
	// joined, or their account is deactivated.
	ErrNotWaiting = errors.New("the person is not waiting for an invitation")
	// ErrNotJoined means there is no password to reset: the person has not used
	// their invitation yet, or their account is deactivated.
	ErrNotJoined = errors.New("the person has not joined")
)

// Service manages accounts and cohorts.
type Service struct{ db *database.DB }

func New(db *database.DB) *Service { return &Service{db: db} }

// Invitation describes an account to create: either an intern of a cohort, or
// someone with roles.
type Invitation struct {
	Name   string `json:"name"`
	Email  string `json:"email"`
	Cohort string `json:"cohort_id"`
	Roles  []Role `json:"roles"`
}

// Role is a role to give. Only the system administrator's has no department.
type Role struct {
	Role       authz.Role `json:"role"`
	Department string     `json:"department_id"`
}

// Link is a one-time link for a person. The token is not stored, so this is the
// only moment it can be shown or sent.
type Link struct {
	Person  authz.ID
	Token   string
	Expires time.Time
}

// Person is whom a link is for.
type Person struct{ Name, Email string }

// Invite creates an account that nobody can sign in to yet, and the link with
// which its owner chooses a password.
func (s *Service) Invite(ctx context.Context, caller authz.Caller, in Invitation) (Link, error) {
	invalid := input.Invalid{}
	in.Name = input.Name(in.Name, "name", invalid)
	in.Email = input.Email(in.Email, "email", invalid)
	account := authz.Account{Grants: readRoles(in.Roles, invalid)}
	var cohort authz.ID
	switch {
	case in.Cohort != "" && len(in.Roles) > 0:
		// An intern who also holds a role needs a confirmation (PM-6), which
		// belongs to adding an existing person to a cohort.
		invalid["roles"] = input.Wrong
	case in.Cohort != "":
		cohort = input.ID(in.Cohort, "cohort_id", invalid)
	case len(in.Roles) == 0:
		invalid["roles"] = input.Required
	}
	if len(invalid) > 0 {
		return Link{}, invalid
	}

	q := queries.New(s.db.Pool())
	var joins time.Time
	if cohort != (authz.ID{}) {
		var err error
		var department authz.ID
		if department, joins, err = firstDay(ctx, q, cohort); err != nil {
			return Link{}, err
		}
		account.InternIn = []authz.ID{department}
	}
	if err := authz.CheckAccount(caller, authz.AccountInvite, account); err != nil {
		return Link{}, err
	}
	if cohort != (authz.ID{}) && joins.IsZero() {
		return Link{}, input.Invalid{"cohort_id": input.Ended}
	}

	token, hash := auth.NewToken()
	link := Link{Token: token}
	err := s.db.InTx(ctx, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := queries.New(tx)
		person, err := q.CreateUser(ctx, queries.CreateUserParams{DisplayName: in.Name, Email: in.Email})
		if refusedAs(err, "23505") { // unique_violation
			return input.Invalid{"email": input.Taken}
		}
		if err != nil {
			return err
		}
		link.Person = person.Bytes
		for _, g := range account.Grants {
			if err := q.GrantRole(ctx, queries.GrantRoleParams{
				UserID: person, Role: queries.GrantedRole(g.Role), DepartmentID: id(g.Department), ActorUserID: id(caller.ID),
			}); err != nil {
				return err
			}
			if err := record(ctx, q, caller.ID, "account.role_change", "user", link.Person); err != nil {
				return err
			}
		}
		if cohort != (authz.ID{}) {
			if err := q.AddMembership(ctx, queries.AddMembershipParams{CohortID: id(cohort), UserID: person, JoinedOn: date(joins)}); err != nil {
				return err
			}
			if err := record(ctx, q, caller.ID, "membership.change", "user", link.Person); err != nil {
				return err
			}
		}
		link.Expires, err = issue(ctx, q, caller, invitation, link.Person, hash)
		return err
	})
	if err != nil {
		return Link{}, fmt.Errorf("invite a person: %w", err)
	}
	return link, nil
}

// linkKind is what a link is for.
type linkKind struct {
	stored     queries.SignInLinkKind
	permission authz.Permission
	issued     string // the audited action of making one
	used       string // and of using it
	refused    error  // why this person cannot have one
}

var (
	invitation = linkKind{queries.SignInLinkKindInvitation, authz.AccountInvite, "account.invite", "account.join", ErrNotWaiting}
	reset      = linkKind{queries.SignInLinkKindPasswordReset, authz.AccountReset, "auth.password_reset", "auth.password_reset", ErrNotJoined}
)

// InviteAgain gives a person who has not joined yet a new link. The one before
// stops working.
func (s *Service) InviteAgain(ctx context.Context, caller authz.Caller, person authz.ID) (Link, error) {
	return s.newLink(ctx, caller, person, invitation)
}

// ResetPassword gives a person who forgot their password a link to choose
// another. The old password works until they do.
func (s *Service) ResetPassword(ctx context.Context, caller authz.Caller, person authz.ID) (Link, error) {
	return s.newLink(ctx, caller, person, reset)
}

func (s *Service) newLink(ctx context.Context, caller authz.Caller, person authz.ID, kind linkKind) (Link, error) {
	token, hash := auth.NewToken()
	link := Link{Person: person, Token: token}
	err := s.db.InTx(ctx, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := queries.New(tx)
		account, hasPassword, err := lockAccount(ctx, q, caller, person)
		if err != nil {
			return err
		}
		// Reading first: a refusal must not reveal an account the caller cannot see.
		for _, p := range []authz.Permission{authz.AccountRead, kind.permission} {
			if err := authz.CheckAccount(caller, p, account); err != nil {
				return err
			}
		}
		if kind == reset && !hasPassword {
			return ErrNotJoined
		}
		link.Expires, err = issue(ctx, q, caller, kind, person, hash)
		return err
	})
	if err != nil {
		return Link{}, fmt.Errorf("make a link for a person: %w", err)
	}
	return link, nil
}

// Invited returns whom an invitation is for, or ErrBadLink.
func (s *Service) Invited(ctx context.Context, token string) (Person, error) {
	return s.owner(ctx, token, invitation)
}

// Resetting returns whose password a reset link is for, or ErrBadLink.
func (s *Service) Resetting(ctx context.Context, token string) (Person, error) {
	return s.owner(ctx, token, reset)
}

// Join sets the password of an invited person, who can then sign in.
func (s *Service) Join(ctx context.Context, token, password string) error {
	return s.choosePassword(ctx, token, password, invitation)
}

// Reset sets another password and ends every session of the person, because
// someone else may know the old one.
func (s *Service) Reset(ctx context.Context, token, password string) error {
	return s.choosePassword(ctx, token, password, reset)
}

func (s *Service) owner(ctx context.Context, token string, kind linkKind) (Person, error) {
	row, _, err := s.open(ctx, token, kind)
	return Person{Name: row.DisplayName, Email: row.Email}, err
}

// choosePassword uses a link up.
func (s *Service) choosePassword(ctx context.Context, token, password string, kind linkKind) error {
	// The link comes first, so a stranger cannot make the server hash passwords.
	row, linkHash, err := s.open(ctx, token, kind)
	if err != nil {
		return err
	}
	invalid := input.Invalid{}
	input.Password(password, "password", invalid)
	if len(invalid) > 0 {
		return invalid
	}
	hash, err := auth.HashPassword(ctx, password)
	if err != nil {
		return fmt.Errorf("hash the password: %w", err)
	}
	err = s.db.InTx(ctx, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := queries.New(tx)
		// This also locks the account, so of two uses at once the second finds
		// no link.
		if err := q.SetPassword(ctx, queries.SetPasswordParams{ID: row.ID, PasswordHash: pgtype.Text{String: hash, Valid: true}}); err != nil {
			return err
		}
		used, err := q.UseLink(ctx, queries.UseLinkParams{TokenHash: linkHash, Kind: kind.stored})
		if err != nil {
			return err
		}
		if used == 0 {
			return ErrBadLink
		}
		if err := q.EndSessionsOf(ctx, row.ID); err != nil {
			return err
		}
		return record(ctx, q, row.ID.Bytes, kind.used, "user", row.ID.Bytes)
	})
	if err != nil {
		return fmt.Errorf("choose a password: %w", err)
	}
	return nil
}

func (s *Service) open(ctx context.Context, token string, kind linkKind) (queries.OpenLinkRow, []byte, error) {
	hash, ok := auth.HashToken(token)
	if !ok {
		return queries.OpenLinkRow{}, nil, ErrBadLink
	}
	row, err := queries.New(s.db.Pool()).OpenLink(ctx, queries.OpenLinkParams{TokenHash: hash, Kind: kind.stored})
	if errors.Is(err, pgx.ErrNoRows) {
		return queries.OpenLinkRow{}, nil, ErrBadLink
	}
	if err != nil {
		return queries.OpenLinkRow{}, nil, fmt.Errorf("look the link up: %w", err)
	}
	return row, hash, nil
}

// lockAccount returns the account as authz sees it, and keeps others from
// changing it until the transaction ends.
func lockAccount(ctx context.Context, q *queries.Queries, caller authz.Caller, person authz.ID) (account authz.Account, hasPassword bool, err error) {
	account.ID = person
	hasPassword, err = q.LockAccount(ctx, id(person))
	if errors.Is(err, pgx.ErrNoRows) {
		return account, false, authz.ErrNotFound
	}
	if err != nil {
		return account, false, err
	}
	held, err := q.RolesOf(ctx, id(person))
	if err != nil {
		return account, false, err
	}
	for _, r := range held {
		account.Grants = append(account.Grants, authz.Grant{Role: authz.Role(r.Role), Department: r.DepartmentID.Bytes})
	}
	internships, err := q.InternshipsOf(ctx, queries.InternshipsOfParams{UserID: id(person), CallerID: id(caller.ID)})
	if err != nil {
		return account, false, err
	}
	for _, i := range internships {
		account.InternIn = append(account.InternIn, i.DepartmentID.Bytes)
		account.NamesCaller = account.NamesCaller || i.NamesCaller
	}
	return account, hasPassword, nil
}

func issue(ctx context.Context, q *queries.Queries, caller authz.Caller, kind linkKind, person authz.ID, hash []byte) (time.Time, error) {
	// Until the scheduler exists (Phase 5), old links go when a new one is made.
	if err := q.DeleteExpiredLinks(ctx); err != nil {
		return time.Time{}, err
	}
	expires, err := q.IssueLink(ctx, queries.IssueLinkParams{Kind: kind.stored, TokenHash: hash, UserID: id(person), IssuedBy: id(caller.ID)})
	if refusedAs(err, "23514") { // check_violation
		return time.Time{}, kind.refused
	}
	if err != nil {
		return time.Time{}, err
	}
	return expires.Time, record(ctx, q, caller.ID, kind.issued, "user", person)
}

// readRoles checks that each role exists, is in the right place and is there once.
func readRoles(roles []Role, invalid input.Invalid) []authz.Grant {
	var grants []authz.Grant
	for _, r := range roles {
		g := authz.Grant{Role: r.Role}
		known := slices.Contains([]authz.Role{authz.Mentor, authz.DepartmentAdmin, authz.HRAdmin, authz.SystemAdmin}, r.Role)
		placed := r.Department == ""
		if r.Role != authz.SystemAdmin {
			g.Department, placed = authz.ParseID(r.Department)
		}
		if !known || !placed || slices.Contains(grants, g) {
			invalid["roles"] = input.Wrong
			return nil
		}
		grants = append(grants, g)
	}
	return grants
}

func record(ctx context.Context, q *queries.Queries, actor authz.ID, action, kind string, target authz.ID) error {
	return q.RecordAudit(ctx, queries.RecordAuditParams{
		ActorUserID: id(actor), Action: action, TargetKind: pgtype.Text{String: kind, Valid: true}, TargetID: id(target), Outcome: "ok",
	})
}

// refusedAs reports whether PostgreSQL refused a statement with this SQLSTATE.
func refusedAs(err error, code string) bool {
	var refused *pgconn.PgError
	return errors.As(err, &refused) && refused.Code == code
}

// id is NULL for none.
func id(i authz.ID) pgtype.UUID { return pgtype.UUID{Bytes: i, Valid: i != authz.ID{}} }

func date(t time.Time) pgtype.Date { return pgtype.Date{Time: t, Valid: true} }
