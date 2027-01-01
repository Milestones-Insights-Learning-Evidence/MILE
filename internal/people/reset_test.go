package people

import (
	"errors"
	"testing"
	"time"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/auth"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/authz"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/input"
)

func TestResetPassword(t *testing.T) {
	t.Parallel()
	w, ctx := newWorld(t)
	sessions := auth.NewSessions(w.DB.DB)
	signIn := func(password string) (string, error) {
		token, _, err := sessions.SignIn(ctx, "omar@acme.test", password, auth.Client{}, "")
		return token, err
	}
	admin := w.as(authz.DepartmentAdmin)
	invited := w.invite(t, w.intern("omar@acme.test"))

	// Before joining there is nothing to reset, and the invitation stays.
	if _, err := w.ResetPassword(ctx, admin, invited.Person); !errors.Is(err, ErrNotJoined) {
		t.Errorf("before joining: err %v; want ErrNotJoined", err)
	}
	if err := w.Reset(ctx, invited.Token, goodPassword); !errors.Is(err, ErrBadLink) {
		t.Errorf("an invitation used as a reset link: err %v; want ErrBadLink", err)
	}
	if err := w.Join(ctx, invited.Token, goodPassword); err != nil {
		t.Fatal(err)
	}

	lost, err := w.ResetPassword(ctx, admin, invited.Person)
	if err != nil {
		t.Fatal(err)
	}
	link, err := w.ResetPassword(ctx, admin, invited.Person)
	if err != nil {
		t.Fatal(err)
	}
	if left := time.Until(link.Expires); left < 23*time.Hour || left > 25*time.Hour {
		t.Errorf("the link lasts %v; want 24 hours", left)
	}
	if _, err := w.Resetting(ctx, lost.Token); !errors.Is(err, ErrBadLink) {
		t.Errorf("the replaced link: err %v; want ErrBadLink", err)
	}
	if person, err := w.Resetting(ctx, link.Token); err != nil || person != (Person{Name: "عمر", Email: "omar@acme.test"}) {
		t.Errorf("the link is for %+v, err %v", person, err)
	}
	if _, err := w.Invited(ctx, link.Token); !errors.Is(err, ErrBadLink) {
		t.Errorf("a reset link used as an invitation: err %v; want ErrBadLink", err)
	}
	old, err := signIn(goodPassword)
	if err != nil {
		t.Errorf("the old password must work until the link is used: %v", err)
	}
	var invalid input.Invalid
	if err := w.Reset(ctx, link.Token, "short"); !errors.As(err, &invalid) {
		t.Errorf("a short password: err %v", err)
	}
	if _, err := sessions.Authenticate(ctx, old); err != nil {
		t.Errorf("a refused reset ended the session: %v", err)
	}

	const another = "another good password"
	if err := w.Reset(ctx, link.Token, another); err != nil {
		t.Fatal(err)
	}
	if _, err := sessions.Authenticate(ctx, old); !errors.Is(err, auth.ErrNotSignedIn) {
		t.Errorf("the session from before: err %v; want ErrNotSignedIn", err)
	}
	if _, err := signIn(goodPassword); !errors.Is(err, auth.ErrWrongCredentials) {
		t.Errorf("the old password: err %v; want ErrWrongCredentials", err)
	}
	if _, err := signIn(another); err != nil {
		t.Errorf("the new password: %v", err)
	}
	if err := w.Reset(ctx, link.Token, goodPassword); !errors.Is(err, ErrBadLink) {
		t.Errorf("the link a second time: err %v; want ErrBadLink", err)
	}
	w.expect(t, `SELECT string_agg(u.display_name || ' on ' || t.display_name, ', ' ORDER BY a.seq)
		FROM audit_events a JOIN users u ON u.id = actor_user_id JOIN users t ON t.id = target_id WHERE a.action = 'auth.password_reset'`,
		"Mona on عمر, Mona on عمر, عمر on عمر")

	w.Exec(t, `UPDATE users SET state = 'deactivated', deactivated_at = now() WHERE email = 'omar@acme.test'`)
	if _, err := w.ResetPassword(ctx, admin, invited.Person); !errors.Is(err, ErrNotJoined) {
		t.Errorf("a deactivated account: err %v; want ErrNotJoined", err)
	}
}

func TestWhoMayResetWhom(t *testing.T) {
	t.Parallel()
	w, ctx := newWorld(t)
	hr := w.invite(t, w.withRoles("layla@acme.test", w.backend, authz.HRAdmin))
	if err := w.Join(ctx, hr.Token, goodPassword); err != nil {
		t.Fatal(err)
	}
	// Mona's own roles, so that she is in her own scope.
	w.Exec(t, `INSERT INTO role_events (user_id, role, department_id, action) SELECT $1::text::uuid, 'hr_admin', $2::text::uuid, 'add'`,
		authz.FormatID(w.mona), authz.FormatID(w.backend))
	for _, tc := range []struct {
		name   string
		caller authz.Caller
		person authz.ID
		want   error
	}{
		{"nobody", authz.Caller{}, hr.Person, authz.ErrNotFound},
		{"HR of another department", w.in(w.sales, authz.HRAdmin), hr.Person, authz.ErrNotFound},
		{"a department administrator", w.as(authz.DepartmentAdmin), hr.Person, authz.ErrForbidden},
		{"a system administrator", w.as(authz.SystemAdmin), hr.Person, authz.ErrForbidden},
		{"an HR administrator, themselves", w.as(authz.HRAdmin), w.mona, authz.ErrForbidden},
		{"an HR administrator", w.as(authz.HRAdmin), hr.Person, nil},
	} {
		if _, err := w.ResetPassword(ctx, tc.caller, tc.person); !errors.Is(err, tc.want) {
			t.Errorf("%s: err %v; want %v", tc.name, err, tc.want)
		}
	}
	w.expect(t, `SELECT count(*)::text FROM sign_in_links`, "1")
}
