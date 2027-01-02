package auth

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/authz"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/database"
	queries "github.com/Milestones-Insights-Learning-Evidence/MILE/internal/db"
)

// Wrong passwords allowed in each period. One person at one address reaches the
// first; an office behind one address, or a guesser who tries many accounts, the
// second; many addresses that guess at one account, the third.
const (
	limitPeriod      = 15 * time.Minute
	limitBoth        = 10
	limitFromAddress = 50
	limitForAccount  = 100
)

var (
	// ErrWrongCredentials means the email and password do not match an account
	// that can sign in. It does not say which was wrong.
	ErrWrongCredentials = errors.New("the email or the password is wrong")
	// ErrNotSignedIn means the token belongs to no session that is still open.
	ErrNotSignedIn = errors.New("not signed in")
)

// TooManyAttempts says how long to wait before the next attempt.
type TooManyAttempts struct{ Wait time.Duration }

func (TooManyAttempts) Error() string { return "too many wrong attempts" }

// Client is where a request comes from. Both parts can be unknown.
type Client struct {
	Address netip.Addr
	Browser string // such as "Firefox on Windows"
}

// Session is one signed-in browser and its person.
type Session struct {
	ID     authz.ID
	Name   string
	Email  string
	Caller authz.Caller
}

// Sessions signs people in and out.
type Sessions struct {
	db                         *database.DB
	both, fromAddress, account *Limiter
}

func NewSessions(db *database.DB) *Sessions {
	return &Sessions{
		db:          db,
		both:        NewLimiter(limitBoth, limitPeriod),
		fromAddress: NewLimiter(limitFromAddress, limitPeriod),
		account:     NewLimiter(limitForAccount, limitPeriod),
	}
}

// NormaliseEmail returns an address in the form accounts are stored under.
func NormaliseEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

// SignIn checks the password and opens a session. The token goes to the browser
// and is not stored. previous is the token the browser already had, if any: that
// session ends, so a browser never keeps two.
func (s *Sessions) SignIn(ctx context.Context, email, password string, client Client, previous string) (token string, expires time.Time, err error) {
	email = NormaliseEmail(email)
	giveBack, err := s.countAttempt(email, client.Address)
	if err != nil {
		return "", time.Time{}, err
	}
	token, expires, err = s.signIn(ctx, email, password, client, previous)
	if !errors.Is(err, ErrWrongCredentials) {
		giveBack()
	}
	return token, expires, err
}

func (s *Sessions) signIn(ctx context.Context, email, password string, client Client, previous string) (string, time.Time, error) {
	fail := func(err error) (string, time.Time, error) { return "", time.Time{}, err }
	q := queries.New(s.db.Pool())
	var account queries.AccountByEmailRow
	// PostgreSQL refuses a zero byte in text, so no account can have one.
	if !strings.ContainsRune(email, 0) {
		var err error
		if account, err = q.AccountByEmail(ctx, email); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fail(fmt.Errorf("look the account up: %w", err))
		}
	}
	// An unknown account has an empty hash, which takes the same time to refuse.
	hash := account.PasswordHash.String
	match, rehash, err := VerifyPassword(ctx, password, hash)
	if err != nil {
		return fail(fmt.Errorf("check the password: %w", err))
	}
	if !match {
		return fail(s.recordFailure(ctx, q, account.ID, client))
	}
	var newHash string
	if rehash {
		// A password that no longer meets the rules keeps its old hash.
		if newHash, err = HashPassword(ctx, password); err != nil && ctx.Err() != nil {
			return fail(fmt.Errorf("hash the password again: %w", err))
		}
	}

	token, tokenHash := NewToken()
	var expires time.Time
	err = s.db.InTx(ctx, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := queries.New(tx)
		current := hash
		if newHash != "" {
			changed, err := q.ReplacePasswordHash(ctx, queries.ReplacePasswordHashParams{ID: account.ID, NewHash: text(newHash), OldHash: text(hash)})
			if err != nil {
				return err
			}
			if changed == 1 {
				current = newHash
			}
		}
		if old, ok := HashToken(previous); ok {
			if err := q.EndSessionByToken(ctx, old); err != nil {
				return err
			}
		}
		if err := q.DeleteExpiredSessions(ctx); err != nil {
			return err
		}
		end, err := q.StartSession(ctx, queries.StartSessionParams{
			TokenHash: tokenHash, UserID: account.ID, PasswordHash: text(current), Ip: address(client.Address), Browser: text(client.Browser),
		})
		if err != nil {
			return err
		}
		expires = end.Time
		return q.RecordAudit(ctx, queries.RecordAuditParams{
			ActorUserID: account.ID, Action: "auth.sign_in", TargetKind: text("user"), TargetID: account.ID, Outcome: "ok", Ip: address(client.Address),
		})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return fail(s.recordFailure(ctx, q, account.ID, client))
	}
	if err != nil {
		return fail(fmt.Errorf("open a session: %w", err))
	}
	return token, expires, nil
}

// recordFailure writes the audit entry of a failed sign-in and returns
// ErrWrongCredentials. For an unknown address the entry has no account, and what
// was typed is not kept (DEC71): it may be a password in the wrong field.
func (s *Sessions) recordFailure(ctx context.Context, q *queries.Queries, account pgtype.UUID, client Client) error {
	entry := queries.RecordAuditParams{Action: "auth.sign_in", Outcome: "failed", Ip: address(client.Address)}
	if account.Valid {
		entry.TargetKind, entry.TargetID = text("user"), account
	}
	if err := q.RecordAudit(ctx, entry); err != nil {
		return fmt.Errorf("record the failed sign-in: %w", err)
	}
	return ErrWrongCredentials
}

// countAttempt counts one attempt under every limit, or under none if one of
// them is reached.
func (s *Sessions) countAttempt(email string, from netip.Addr) (giveBack func(), err error) {
	place := AddressKey(from)
	// A hash, because the text can be a megabyte long.
	sum := sha256.Sum256([]byte(email))
	who := string(sum[:])
	limits := []struct {
		limiter *Limiter
		key     string
	}{{s.both, who + place}, {s.fromAddress, place}, {s.account, who}}
	for i, l := range limits {
		if wait := l.limiter.Take(l.key); wait > 0 {
			for _, taken := range limits[:i] {
				taken.limiter.Return(taken.key)
			}
			return nil, TooManyAttempts{Wait: wait}
		}
	}
	return func() {
		for _, l := range limits {
			l.limiter.Return(l.key)
		}
	}, nil
}

// AddressKey is what a Limiter counts an address under. One IPv6 customer has
// at least a /64 of addresses, so they count as one.
func AddressKey(a netip.Addr) string {
	if a.Is6() && !a.Is4In6() {
		if prefix, err := a.WithZone("").Prefix(64); err == nil {
			return prefix.String()
		}
	}
	return a.Unmap().String()
}

// Authenticate returns the open session of a token, with the person's roles as
// they are now, or ErrNotSignedIn.
func (s *Sessions) Authenticate(ctx context.Context, token string) (Session, error) {
	hash, ok := HashToken(token)
	if !ok {
		return Session{}, ErrNotSignedIn
	}
	q := queries.New(s.db.Pool())
	row, err := q.SessionByToken(ctx, hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNotSignedIn
	}
	if err != nil {
		return Session{}, fmt.Errorf("look the session up: %w", err)
	}
	roles, err := q.RolesOf(ctx, row.UserID)
	if err != nil {
		return Session{}, fmt.Errorf("read the person's roles: %w", err)
	}
	session := Session{ID: row.ID.Bytes, Name: row.DisplayName, Email: row.Email, Caller: authz.Caller{ID: row.UserID.Bytes}}
	for _, r := range roles {
		session.Caller.Grants = append(session.Caller.Grants, authz.Grant{Role: authz.Role(r.Role), Department: r.DepartmentID.Bytes})
	}
	return session, nil
}

// SignOut ends the session. Ending one that has already ended is not an error.
func (s *Sessions) SignOut(ctx context.Context, session Session, client Client) error {
	err := s.db.InTx(ctx, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := queries.New(tx)
		ended, err := q.EndSession(ctx, pgtype.UUID{Bytes: session.ID, Valid: true})
		if err != nil || ended == 0 {
			return err
		}
		person := pgtype.UUID{Bytes: session.Caller.ID, Valid: true}
		return q.RecordAudit(ctx, queries.RecordAuditParams{
			ActorUserID: person, Action: "auth.sign_out", TargetKind: text("user"), TargetID: person, Outcome: "ok", Ip: address(client.Address),
		})
	})
	if err != nil {
		return fmt.Errorf("end the session: %w", err)
	}
	return nil
}

// ChangePassword replaces the person's password, which takes the one they have:
// wrong ones count towards the limits of signing in. It ends all their sessions
// and any unused link, and opens a new session for this browser.
func (s *Sessions) ChangePassword(ctx context.Context, session Session, current, next string, client Client) (token string, expires time.Time, err error) {
	giveBack, err := s.countAttempt(session.Email, client.Address)
	if err != nil {
		return "", time.Time{}, err
	}
	token, expires, err = s.changePassword(ctx, session, current, next, client)
	if !errors.Is(err, ErrWrongCredentials) {
		giveBack()
	}
	return token, expires, err
}

func (s *Sessions) changePassword(ctx context.Context, session Session, current, next string, client Client) (string, time.Time, error) {
	fail := func(err error) (string, time.Time, error) { return "", time.Time{}, err }
	person := pgtype.UUID{Bytes: session.Caller.ID, Valid: true}
	entry := queries.RecordAuditParams{
		ActorUserID: person, Action: "auth.password_change", TargetKind: text("user"), TargetID: person, Outcome: "ok", Ip: address(client.Address),
	}
	q := queries.New(s.db.Pool())
	account, err := q.AccountByEmail(ctx, session.Email)
	if err != nil {
		return fail(fmt.Errorf("look the account up: %w", err))
	}
	match, _, err := VerifyPassword(ctx, current, account.PasswordHash.String)
	if err != nil {
		return fail(fmt.Errorf("check the password: %w", err))
	}
	if !match {
		entry.Outcome = "failed"
		if err := q.RecordAudit(ctx, entry); err != nil {
			return fail(fmt.Errorf("record the failed password change: %w", err))
		}
		return fail(ErrWrongCredentials)
	}
	hash, err := HashPassword(ctx, next)
	if err != nil {
		return fail(fmt.Errorf("hash the new password: %w", err))
	}
	token, tokenHash := NewToken()
	var expires time.Time
	err = s.db.InTx(ctx, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := queries.New(tx)
		changed, err := q.ReplacePasswordHash(ctx, queries.ReplacePasswordHashParams{ID: person, NewHash: text(hash), OldHash: account.PasswordHash})
		if err != nil {
			return err
		}
		if changed == 0 { // it was changed meanwhile, so this one is no longer right
			return ErrWrongCredentials
		}
		if err := q.EndSessionsOf(ctx, person); err != nil {
			return err
		}
		if err := q.DeleteLinkOf(ctx, person); err != nil {
			return err
		}
		end, err := q.StartSession(ctx, queries.StartSessionParams{
			TokenHash: tokenHash, UserID: person, PasswordHash: text(hash), Ip: address(client.Address), Browser: text(client.Browser),
		})
		if err != nil {
			return err
		}
		expires = end.Time
		return q.RecordAudit(ctx, entry)
	})
	if err != nil {
		return fail(fmt.Errorf("change the password: %w", err))
	}
	return token, expires, nil
}

// text is NULL when empty.
func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

// address is NULL when unknown.
func address(a netip.Addr) *netip.Addr {
	if !a.IsValid() {
		return nil
	}
	return &a
}
