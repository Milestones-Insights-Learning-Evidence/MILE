package auth

import (
	"context"
	"encoding/hex"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/authz"
	queries "github.com/Milestones-Insights-Learning-Evidence/MILE/internal/db"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/dbtest"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/dbtest/migrated"
)

const goodPassword = "correct horse battery"

var home = Client{Address: netip.MustParseAddr("41.33.10.7"), Browser: "Firefox on Windows"}

// withAccounts returns a database with a system administrator who is also HR
// administrator of a department, someone without a password, and someone
// deactivated.
func withAccounts(t *testing.T) (migrated.DB, context.Context) {
	t.Helper()
	db := migrated.New(t)
	ctx := dbtest.Context(t)
	hash, err := HashPassword(ctx, goodPassword)
	if err != nil {
		t.Fatal(err)
	}
	db.Exec(t, `INSERT INTO installation DEFAULT VALUES`)
	db.Exec(t, `INSERT INTO organisations (name) VALUES ('Acme')`)
	db.Exec(t, `INSERT INTO departments (organisation_id, name) SELECT id, 'Backend' FROM organisations`)
	db.Exec(t, `INSERT INTO users (display_name, email, password_hash) VALUES ('Mona', 'mona@acme.test', $1), ('Omar', 'omar@acme.test', NULL)`, hash)
	db.Exec(t, `INSERT INTO users (display_name, email, password_hash, state, deactivated_at) VALUES ('Layla', 'layla@acme.test', $1, 'deactivated', now())`, hash)
	db.Exec(t, `INSERT INTO role_events (user_id, role, action) SELECT id, 'system_admin', 'add' FROM users WHERE display_name = 'Mona'`)
	db.Exec(t, `INSERT INTO role_events (user_id, role, department_id, action) SELECT u.id, 'hr_admin', d.id, 'add' FROM users u, departments d WHERE display_name = 'Mona'`)
	return db, ctx
}

func TestSignInAndOut(t *testing.T) {
	t.Parallel()
	db, ctx := withAccounts(t)
	s := NewSessions(db.DB)

	token, expires, err := s.SignIn(ctx, " Mona@Acme.Test ", goodPassword, home, "")
	if err != nil {
		t.Fatal(err)
	}
	if left := time.Until(expires); left < 11*time.Hour || left > 13*time.Hour {
		t.Errorf("the session lasts %v; want 12 hours", left)
	}
	hash, _ := HashToken(token)
	if got := db.Text(t, `SELECT encode(token_hash, 'hex') || ' ' || host(ip) || ' ' || browser FROM sessions`); got != hex.EncodeToString(hash)+" 41.33.10.7 Firefox on Windows" {
		t.Errorf("the stored session: %s", got)
	}

	session, err := s.Authenticate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	if session.Name != "Mona" || session.Email != "mona@acme.test" || len(session.Caller.Grants) != 2 {
		t.Errorf("session %+v", session)
	}
	if err := authz.Check(session.Caller, authz.SettingsSystem, authz.Record{}); err != nil {
		t.Errorf("the administrator may not change settings: %v", err)
	}
	if !slices.ContainsFunc(session.Caller.Grants, func(g authz.Grant) bool {
		return g.Role == authz.HRAdmin && g.Department != authz.ID{}
	}) {
		t.Errorf("grants %+v; want HR administrator of a department", session.Caller.Grants)
	}
	// A role change counts from the next request.
	db.Exec(t, `INSERT INTO role_events (user_id, role, department_id, action) SELECT u.id, 'mentor', d.id, 'add' FROM users u, departments d WHERE display_name = 'Mona'`)
	if session, err = s.Authenticate(ctx, token); err != nil || len(session.Caller.Grants) != 3 {
		t.Errorf("after a new role: %d grants, err %v; want 3", len(session.Caller.Grants), err)
	}

	for range 2 { // the second time there is nothing to end, and nothing to record
		if err := s.SignOut(ctx, session, home); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Authenticate(ctx, token); !errors.Is(err, ErrNotSignedIn) {
		t.Errorf("after signing out: err %v; want ErrNotSignedIn", err)
	}
	if got := db.Text(t, `SELECT string_agg(action || ' ' || outcome || ' ' || host(ip) || ' ' || (actor_user_id = target_id), ', ' ORDER BY seq) FROM audit_events`); got != "auth.sign_in ok 41.33.10.7 true, auth.sign_out ok 41.33.10.7 true" {
		t.Errorf("audit: %s", got)
	}
}

func TestFailedSignIns(t *testing.T) {
	t.Parallel()
	db, ctx := withAccounts(t)
	s := NewSessions(db.DB)
	for _, tc := range []struct{ name, email, password, target string }{
		{"a wrong password", "mona@acme.test", "typed-wrong-password", "Mona"},
		{"an empty password", "mona@acme.test", "", "Mona"},
		{"a very long password", "mona@acme.test", strings.Repeat("a", 5000), "Mona"},
		{"no password on the account", "omar@acme.test", goodPassword, "Omar"},
		{"no password on the account, none given", "omar@acme.test", "", "Omar"},
		{"a deactivated account", "layla@acme.test", goodPassword, "Layla"},
		{"an unknown account", "typed-by-a-stranger@acme.test", goodPassword, ""},
		{"a zero byte", "mona@acme.test\x00", goodPassword, ""},
		{"nothing", "", "", ""},
	} {
		before := db.Text(t, `SELECT coalesce(max(seq), 0)::text FROM audit_events`)
		if token, _, err := s.SignIn(ctx, tc.email, tc.password, home, ""); !errors.Is(err, ErrWrongCredentials) || token != "" {
			t.Errorf("%s: err %v; want ErrWrongCredentials and no token", tc.name, err)
		}
		if got := db.Text(t, `SELECT a.action || ' ' || a.outcome || ' ' || host(a.ip) || ' ' || coalesce(u.display_name, '') || (a.actor_user_id IS NULL)
			FROM audit_events a LEFT JOIN users u ON u.id = a.target_id WHERE a.seq > $1::text::bigint`, before); got != "auth.sign_in failed 41.33.10.7 "+tc.target+"true" {
			t.Errorf("%s: audit %q", tc.name, got)
		}
	}
	if n := db.Text(t, `SELECT count(*)::text FROM sessions`); n != "0" {
		t.Errorf("%s sessions; want none", n)
	}
	// DEC71: nothing a person typed is kept.
	if n := db.Text(t, `SELECT count(*)::text FROM audit_events a WHERE a::text LIKE '%typed%' OR a::text LIKE '%acme%'`); n != "0" {
		t.Errorf("%s audit entries hold what was typed", n)
	}
}

func TestWhatEndsASession(t *testing.T) {
	t.Parallel()
	db, ctx := withAccounts(t)
	s := NewSessions(db.DB)
	open := func(previous string) string {
		t.Helper()
		token, _, err := s.SignIn(ctx, "mona@acme.test", goodPassword, home, previous)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	ended := func(what, token string) {
		t.Helper()
		if _, err := s.Authenticate(ctx, token); !errors.Is(err, ErrNotSignedIn) {
			t.Errorf("%s: err %v; want ErrNotSignedIn", what, err)
		}
	}

	first, other := open(""), open("")
	second := open(first)
	ended("signing in again in the same browser", first)
	for _, token := range []string{second, other} {
		if _, err := s.Authenticate(ctx, token); err != nil {
			t.Errorf("another browser's session ended: %v", err)
		}
	}
	for _, token := range []string{"", "x", second + "A", second[:42] + "!"} {
		ended("a token that is none", token)
	}

	db.Exec(t, `UPDATE sessions SET expires_at = now() - interval '1 second'`)
	ended("its time", second)
	third := open("")
	if n := db.Text(t, `SELECT count(*)::text FROM sessions`); n != "1" {
		t.Errorf("%s sessions after a sign-in; want the expired ones gone", n)
	}

	// Someone else must hold the roles before Mona can be deactivated.
	db.Exec(t, `UPDATE users SET password_hash = (SELECT password_hash FROM users WHERE display_name = 'Mona') WHERE display_name = 'Omar'`)
	db.Exec(t, `INSERT INTO role_events (user_id, role, department_id, action) SELECT o.id, r.role, r.department_id, 'add' FROM users o, user_roles r WHERE o.display_name = 'Omar'`)
	db.Exec(t, `UPDATE users SET state = 'deactivated', deactivated_at = now() WHERE display_name = 'Mona'`)
	ended("deactivation", third)
}

// The password can change between checking it and opening the session.
func TestNoSessionForAPasswordThatJustChanged(t *testing.T) {
	t.Parallel()
	db, ctx := withAccounts(t)
	var id pgtype.UUID
	if err := db.Admin.QueryRow(ctx, `SELECT id FROM users WHERE display_name = 'Mona'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	_, hash := NewToken()
	if _, err := queries.New(db.Pool()).StartSession(ctx, queries.StartSessionParams{TokenHash: hash, UserID: id, PasswordHash: text("the hash before the change")}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("err %v; want no session", err)
	}
}

func TestSignInRenewsAnOldHash(t *testing.T) {
	t.Parallel()
	db, ctx := withAccounts(t)
	old := params{memoryKiB: 32 * 1024, iterations: 2, threads: 1}
	salt := make([]byte, saltBytes)
	key, err := derive(ctx, goodPassword, salt, old)
	if err != nil {
		t.Fatal(err)
	}
	db.Exec(t, `UPDATE users SET password_hash = $1 WHERE display_name = 'Mona'`, encode(old, salt, key))
	s := NewSessions(db.DB)
	for range 2 {
		if _, _, err := s.SignIn(ctx, "mona@acme.test", goodPassword, home, ""); err != nil {
			t.Fatal(err)
		}
		if hash := db.Text(t, `SELECT password_hash FROM users WHERE display_name = 'Mona'`); !strings.HasPrefix(hash, "$argon2id$v=19$m=65536,t=3,p=4$") {
			t.Errorf("the stored hash is %.40s; want today's costs", hash)
		}
	}
}

func TestSignInLimits(t *testing.T) {
	t.Parallel()
	db, ctx := withAccounts(t)
	at := func(address string) Client { return Client{Address: netip.MustParseAddr(address)} }
	expect := func(s *Sessions, what, email, password string, from Client, want error) {
		t.Helper()
		_, _, err := s.SignIn(ctx, email, password, from, "")
		var tooMany TooManyAttempts
		if want == nil && err != nil || want != nil && !errors.Is(err, want) && !(errors.As(want, &tooMany) && errors.As(err, &tooMany) && tooMany.Wait > 0) {
			t.Errorf("%s: err %v; want %v", what, err, want)
		}
	}
	limits := func(both, fromAddress, account int) *Sessions {
		s := NewSessions(db.DB)
		s.both, s.fromAddress, s.account = NewLimiter(both, time.Hour), NewLimiter(fromAddress, time.Hour), NewLimiter(account, time.Hour)
		return s
	}
	const mona, omar = "mona@acme.test", "omar@acme.test"
	office, cafe := at("41.33.10.7"), at("41.33.10.8")

	s := limits(2, 100, 100)
	for range 3 {
		expect(s, "right passwords do not count", mona, goodPassword, office, nil)
	}
	expect(s, "first", mona, "wrong", office, ErrWrongCredentials)
	expect(s, "second", "MONA@acme.test", "wrong", office, ErrWrongCredentials)
	expect(s, "third, even with the right password", mona, goodPassword, office, TooManyAttempts{})
	expect(s, "the same person elsewhere", mona, goodPassword, cafe, nil)
	expect(s, "a colleague in the same office", omar, "wrong", office, ErrWrongCredentials)

	s = limits(100, 2, 100)
	expect(s, "one account", mona, "wrong", at("2001:db8::1"), ErrWrongCredentials)
	expect(s, "another account", "nobody@acme.test", "wrong", at("2001:db8::2"), ErrWrongCredentials)
	expect(s, "the same network", mona, goodPassword, at("2001:db8::3"), TooManyAttempts{})
	expect(s, "another network", mona, goodPassword, at("2001:db8:0:1::3"), nil)

	s = limits(100, 100, 2)
	expect(s, "one address", mona, "wrong", office, ErrWrongCredentials)
	expect(s, "another address", mona, "wrong", cafe, ErrWrongCredentials)
	expect(s, "a third address", mona, goodPassword, at("41.33.10.9"), TooManyAttempts{})
	expect(s, "another account", omar, "wrong", office, ErrWrongCredentials)
}
