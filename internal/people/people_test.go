package people

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sync"
	"testing"
	"time"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/auth"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/authz"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/dbtest"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/dbtest/migrated"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/input"
)

const goodPassword = "correct horse battery"

// world is an installation with two departments, Backend and Sales, one person
// who has every administrator role in Backend, and a cohort in each department.
type world struct {
	migrated.DB
	*Service
	backend, sales, mona     authz.ID
	backendCohort, salesTeam authz.ID
}

func newWorld(t *testing.T) (world, context.Context) {
	t.Helper()
	db := migrated.New(t)
	w := world{DB: db, Service: New(db.DB)}
	db.Exec(t, `INSERT INTO installation (time_zone) VALUES ('Africa/Cairo')`)
	db.Exec(t, `INSERT INTO organisations (name) VALUES ('Acme')`)
	db.Exec(t, `INSERT INTO departments (organisation_id, name) SELECT id, unnest('{Backend,Sales}'::text[]) FROM organisations`)
	db.Exec(t, `INSERT INTO users (display_name, email, password_hash) VALUES ('Mona', 'mona@acme.test', 'x')`)
	w.backend = w.id(t, `SELECT id::text FROM departments WHERE name = 'Backend'`)
	w.sales = w.id(t, `SELECT id::text FROM departments WHERE name = 'Sales'`)
	w.mona = w.id(t, `SELECT id::text FROM users`)
	w.backendCohort = w.cohort(t, w.backend, -10, 80)
	w.salesTeam = w.cohort(t, w.sales, -10, 80)
	return w, dbtest.Context(t)
}

func (w world) id(t *testing.T, sql string, args ...any) authz.ID {
	t.Helper()
	id, ok := authz.ParseID(w.Text(t, sql, args...))
	if !ok {
		t.Fatalf("%s gave no id", sql)
	}
	return id
}

// cohort adds one that runs between two days, counted from today.
func (w world) cohort(t *testing.T, department authz.ID, from, to int) authz.ID {
	t.Helper()
	return w.id(t, `INSERT INTO cohorts (department_id, name, starts_on, ends_on)
		VALUES ($1::text::uuid, gen_random_uuid()::text, current_date + $2::int, current_date + $3::int) RETURNING id::text`,
		authz.FormatID(department), from, to)
}

// as is Mona with these roles in Backend, or in Sales.
func (w world) as(roles ...authz.Role) authz.Caller { return w.in(w.backend, roles...) }

func (w world) in(department authz.ID, roles ...authz.Role) authz.Caller {
	c := authz.Caller{ID: w.mona}
	for _, r := range roles {
		g := authz.Grant{Role: r, Department: department}
		if r == authz.SystemAdmin {
			g.Department = authz.ID{}
		}
		c.Grants = append(c.Grants, g)
	}
	return c
}

func (w world) intern(email string) Invitation {
	return Invitation{Name: "عمر", Email: email, Cohort: authz.FormatID(w.backendCohort)}
}

func (w world) withRoles(email string, department authz.ID, roles ...authz.Role) Invitation {
	in := Invitation{Name: "Layla", Email: email}
	for _, r := range roles {
		given := Role{Role: r}
		if r != authz.SystemAdmin {
			given.Department = authz.FormatID(department)
		}
		in.Roles = append(in.Roles, given)
	}
	return in
}

func (w world) invite(t *testing.T, in Invitation) Link {
	t.Helper()
	link, err := w.Invite(dbtest.Context(t), w.as(authz.DepartmentAdmin, authz.HRAdmin, authz.SystemAdmin), in)
	if err != nil {
		t.Fatal(err)
	}
	return link
}

func (w world) expect(t *testing.T, sql, want string, args ...any) {
	t.Helper()
	if got := w.Text(t, sql, args...); got != want {
		t.Errorf("%s\n got %q; want %q", sql, got, want)
	}
}

func TestAnInternIsInvitedAndJoins(t *testing.T) {
	t.Parallel()
	w, ctx := newWorld(t)
	sessions := auth.NewSessions(w.DB.DB)
	signIn := func(password string) error {
		_, _, err := sessions.SignIn(ctx, "omar@acme.test", password, auth.Client{}, "")
		return err
	}

	link, err := w.Invite(ctx, w.as(authz.DepartmentAdmin), w.intern(" Omar@Acme.Test "))
	if err != nil {
		t.Fatal(err)
	}
	if left := time.Until(link.Expires); left < 167*time.Hour || left > 169*time.Hour {
		t.Errorf("the link lasts %v; want 7 days", left)
	}
	person := authz.FormatID(link.Person)
	w.expect(t, `SELECT display_name || ' ' || email || ' ' || state || ' ' || (password_hash IS NULL) FROM users WHERE id = $1::text::uuid`, "عمر omar@acme.test active true", person)
	w.expect(t, `SELECT (m.cohort_id = $2::text::uuid) || ' ' || (joined_on = (now() AT TIME ZONE 'Africa/Cairo')::date) FROM memberships m WHERE user_id = $1::text::uuid`, "true true", person, authz.FormatID(w.backendCohort))
	w.expect(t, `SELECT count(*)::text FROM user_roles WHERE user_id = $1::text::uuid`, "0", person)
	w.expect(t, `SELECT (encode(token_hash, 'hex') = encode(sha256(decode(translate($1, '-_', '+/') || '=', 'base64')), 'hex')) || ' ' || (issued_by = $2::text::uuid) FROM sign_in_links`, "true true", link.Token, authz.FormatID(w.mona))

	if err := signIn(""); !errors.Is(err, auth.ErrWrongCredentials) {
		t.Errorf("before joining: err %v; want ErrWrongCredentials", err)
	}
	if invited, err := w.Invited(ctx, link.Token); err != nil || invited != (Person{Name: "عمر", Email: "omar@acme.test"}) {
		t.Errorf("the invitation is for %+v, err %v", invited, err)
	}
	var invalid input.Invalid
	if err := w.Join(ctx, link.Token, "short"); !errors.As(err, &invalid) || invalid["password"] != input.TooShort {
		t.Errorf("a short password: err %v", err)
	}
	// A refused password does not use the link up.
	if err := w.Join(ctx, link.Token, goodPassword); err != nil {
		t.Fatal(err)
	}
	if err := signIn(goodPassword); err != nil {
		t.Errorf("after joining: %v", err)
	}

	if _, err := w.Invited(ctx, link.Token); !errors.Is(err, ErrBadLink) {
		t.Errorf("a used link opens: err %v", err)
	}
	if err := w.Join(ctx, link.Token, "another good password"); !errors.Is(err, ErrBadLink) {
		t.Errorf("a used link joins: err %v", err)
	}
	if err := signIn(goodPassword); err != nil {
		t.Errorf("the second use changed the password: %v", err)
	}
	w.expect(t, `SELECT string_agg(a.action || ' by ' || u.display_name || ' on ' || t.display_name, ', ' ORDER BY a.seq)
		FROM audit_events a JOIN users u ON u.id = actor_user_id JOIN users t ON t.id = target_id WHERE a.action NOT LIKE 'auth.%'`,
		"membership.change by Mona on عمر, account.invite by Mona on عمر, account.join by عمر on عمر")
}

func TestInviteWithRoles(t *testing.T) {
	t.Parallel()
	w, _ := newWorld(t)
	link := w.invite(t, w.withRoles("layla@acme.test", w.backend, authz.Mentor, authz.DepartmentAdmin))
	w.expect(t, `SELECT string_agg(e.role || ' in ' || d.name || ' by ' || u.display_name, ', ' ORDER BY e.seq)
		FROM role_events e JOIN departments d ON d.id = e.department_id JOIN users u ON u.id = e.actor_user_id WHERE e.user_id = $1::text::uuid`,
		"mentor in Backend by Mona, department_admin in Backend by Mona", authz.FormatID(link.Person))
	w.expect(t, `SELECT string_agg(action, ', ' ORDER BY seq) FROM audit_events`, "account.role_change, account.role_change, account.invite")
	w.expect(t, `SELECT count(*)::text FROM memberships`, "0")
	link = w.invite(t, w.withRoles("sara@acme.test", w.backend, authz.SystemAdmin))
	w.expect(t, `SELECT role::text || (department_id IS NULL) FROM user_roles WHERE user_id = $1::text::uuid`, "system_admintrue", authz.FormatID(link.Person))
}

func TestWhoMayInviteWhom(t *testing.T) {
	t.Parallel()
	w, ctx := newWorld(t)
	inSales := w.intern("new@acme.test")
	inSales.Cohort = authz.FormatID(w.salesTeam)
	unknown := w.intern("new@acme.test")
	unknown.Cohort = "01020304-0506-0708-090a-0b0c0d0e0f10"
	for _, tc := range []struct {
		name   string
		caller authz.Caller
		in     Invitation
	}{
		{"nobody", authz.Caller{}, w.intern("new@acme.test")},
		{"an intern", w.as(), w.intern("new@acme.test")},
		{"a mentor", w.as(authz.Mentor), w.intern("new@acme.test")},
		{"a system administrator, an intern", w.as(authz.SystemAdmin), w.intern("new@acme.test")},
		{"a system administrator, an HR administrator", w.as(authz.SystemAdmin), w.withRoles("new@acme.test", w.backend, authz.HRAdmin)},
		{"a department administrator, an HR administrator", w.as(authz.DepartmentAdmin), w.withRoles("new@acme.test", w.backend, authz.HRAdmin)},
		{"a department administrator, a mentor who is also HR", w.as(authz.DepartmentAdmin), w.withRoles("new@acme.test", w.backend, authz.Mentor, authz.HRAdmin)},
		{"an HR administrator, a system administrator", w.as(authz.HRAdmin), w.withRoles("new@acme.test", w.backend, authz.SystemAdmin)},
		{"an HR administrator, a mentor elsewhere", w.as(authz.HRAdmin), w.withRoles("new@acme.test", w.sales, authz.Mentor)},
		{"a cohort of another department", w.as(authz.HRAdmin, authz.SystemAdmin), inSales},
		{"a cohort that does not exist", w.as(authz.HRAdmin, authz.SystemAdmin), unknown},
	} {
		if _, err := w.Invite(ctx, tc.caller, tc.in); !errors.Is(err, authz.ErrForbidden) {
			t.Errorf("%s: err %v; want ErrForbidden", tc.name, err)
		}
	}
	w.expect(t, `SELECT (SELECT count(*) FROM users) || ' ' || (SELECT count(*) FROM audit_events)`, "1 0")
}

func TestInvitationRules(t *testing.T) {
	t.Parallel()
	w, ctx := newWorld(t)
	everything := w.as(authz.DepartmentAdmin, authz.HRAdmin, authz.SystemAdmin)
	over := w.intern("new@acme.test")
	over.Cohort = authz.FormatID(w.cohort(t, w.backend, -90, -3))
	both := w.withRoles("new@acme.test", w.backend, authz.Mentor)
	both.Cohort = authz.FormatID(w.backendCohort)
	roles := func(roles ...Role) Invitation {
		return Invitation{Name: "Layla", Email: "new@acme.test", Roles: roles}
	}
	backend := authz.FormatID(w.backend)
	badCohort := w.intern("new@acme.test")
	badCohort.Cohort = "first"
	for name, tc := range map[string]struct {
		in   Invitation
		want input.Invalid
	}{
		"empty":                             {Invitation{}, input.Invalid{"name": "required", "email": "required", "roles": "required"}},
		"taken":                             {w.intern("MONA@acme.test"), input.Invalid{"email": "taken"}},
		"a cohort that is over":             {over, input.Invalid{"cohort_id": "ended"}},
		"a cohort and a role":               {both, input.Invalid{"roles": "invalid"}},
		"not an id":                         {badCohort, input.Invalid{"cohort_id": "invalid"}},
		"the intern role":                   {roles(Role{authz.Intern, backend}), input.Invalid{"roles": "invalid"}},
		"an unknown role":                   {roles(Role{"owner", backend}), input.Invalid{"roles": "invalid"}},
		"a mentor of nothing":               {roles(Role{authz.Mentor, ""}), input.Invalid{"roles": "invalid"}},
		"a system administrator of Backend": {roles(Role{authz.SystemAdmin, backend}), input.Invalid{"roles": "invalid"}},
		"the same role twice":               {roles(Role{authz.Mentor, backend}, Role{authz.Mentor, backend}), input.Invalid{"roles": "invalid"}},
	} {
		_, err := w.Invite(ctx, everything, tc.in)
		var got input.Invalid
		if !errors.As(err, &got) || !maps.Equal(got, tc.want) {
			t.Errorf("%s: err %v (%v); want %v", name, err, got, tc.want)
		}
	}
	w.expect(t, `SELECT (SELECT count(*) FROM users) || ' ' || (SELECT count(*) FROM memberships) || ' ' || (SELECT count(*) FROM sign_in_links)`, "1 0 0")
}

func TestInviteAgain(t *testing.T) {
	t.Parallel()
	w, ctx := newWorld(t)
	first := w.invite(t, w.intern("omar@acme.test"))
	again := func(caller authz.Caller, person authz.ID) (Link, error) { return w.InviteAgain(ctx, caller, person) }

	second, err := again(w.as(authz.DepartmentAdmin), first.Person)
	if err != nil {
		t.Fatal(err)
	}
	if second.Person != first.Person || second.Token == first.Token || time.Until(second.Expires) < 167*time.Hour {
		t.Errorf("the second link: %+v", second)
	}
	if err := w.Join(ctx, first.Token, goodPassword); !errors.Is(err, ErrBadLink) {
		t.Errorf("the replaced link joins: err %v", err)
	}
	if err := w.Join(ctx, second.Token, goodPassword); err != nil {
		t.Errorf("the new link: %v", err)
	}
	// Otherwise an invitation would be a way to take over someone's account.
	if _, err := again(w.as(authz.DepartmentAdmin), first.Person); !errors.Is(err, ErrNotWaiting) {
		t.Errorf("someone who joined: err %v; want ErrNotWaiting", err)
	}
	gone := w.invite(t, w.intern("gone@acme.test"))
	w.Exec(t, `UPDATE users SET state = 'deactivated', deactivated_at = now() WHERE email = 'gone@acme.test'`)
	if _, err := again(w.as(authz.DepartmentAdmin), gone.Person); !errors.Is(err, ErrNotWaiting) {
		t.Errorf("someone deactivated: err %v; want ErrNotWaiting", err)
	}
	if _, err := w.Invited(ctx, gone.Token); !errors.Is(err, ErrBadLink) {
		t.Errorf("the link of someone deactivated: err %v; want ErrBadLink", err)
	}

	hr := w.invite(t, w.withRoles("layla@acme.test", w.backend, authz.HRAdmin))
	waiting := w.invite(t, w.intern("sara@acme.test"))
	w.Exec(t, `INSERT INTO membership_mentor_events (membership_id, mentor_user_id, action, actor_user_id)
		SELECT m.id, $1::text::uuid, 'add', $1::text::uuid FROM memberships m JOIN users u ON u.id = m.user_id WHERE u.email = 'sara@acme.test'`, authz.FormatID(w.mona))
	for _, tc := range []struct {
		name   string
		caller authz.Caller
		person authz.ID
		want   error
	}{
		{"nobody", authz.Caller{}, waiting.Person, authz.ErrNotFound},
		{"an account that does not exist", w.as(authz.SystemAdmin), authz.ID{1}, authz.ErrNotFound},
		{"HR of another department", w.in(w.sales, authz.HRAdmin), waiting.Person, authz.ErrNotFound},
		{"the intern's own mentor", w.as(authz.Mentor), waiting.Person, authz.ErrForbidden},
		{"a mentor of someone else", w.as(authz.Mentor), hr.Person, authz.ErrNotFound},
		{"a department administrator, an HR administrator", w.as(authz.DepartmentAdmin), hr.Person, authz.ErrForbidden},
		{"a system administrator, an HR administrator", w.as(authz.SystemAdmin), hr.Person, authz.ErrForbidden},
	} {
		if _, err := again(tc.caller, tc.person); !errors.Is(err, tc.want) {
			t.Errorf("%s: err %v; want %v", tc.name, err, tc.want)
		}
	}
	for _, link := range []Link{hr, waiting} { // the refusals replaced nothing
		if _, err := w.Invited(ctx, link.Token); err != nil {
			t.Errorf("a link stopped working: %v", err)
		}
	}
}

func TestLinksThatDoNotWork(t *testing.T) {
	t.Parallel()
	w, ctx := newWorld(t)
	old := w.invite(t, w.intern("omar@acme.test"))
	w.Exec(t, `UPDATE sign_in_links SET expires_at = now() - interval '1 second'`)
	// A reset link is a different thing, even though it is stored in the same table.
	reset, hash := auth.NewToken()
	w.Exec(t, `INSERT INTO sign_in_links (kind, token_hash, user_id) SELECT 'password_reset', $1, id FROM users WHERE display_name = 'Mona'`, hash)
	unknown, _ := auth.NewToken()
	for name, token := range map[string]string{"too old": old.Token, "a reset link": reset, "unknown": unknown, "empty": "", "not a token": "omar@acme.test"} {
		if _, err := w.Invited(ctx, token); !errors.Is(err, ErrBadLink) {
			t.Errorf("%s: open: err %v; want ErrBadLink", name, err)
		}
		// The password is bad as well, and only the link is answered for.
		if err := w.Join(ctx, token, "short"); !errors.Is(err, ErrBadLink) {
			t.Errorf("%s: join: err %v; want ErrBadLink", name, err)
		}
	}
	w.expect(t, `SELECT count(*)::text FROM sign_in_links WHERE expires_at < now()`, "1")
	w.invite(t, w.intern("sara@acme.test"))
	w.expect(t, `SELECT count(*)::text FROM sign_in_links WHERE expires_at < now()`, "0")
	if _, err := w.InviteAgain(ctx, w.as(authz.DepartmentAdmin), old.Person); err != nil {
		t.Errorf("a new link after the old one ran out: %v", err)
	}
}

// Of several attempts at the same moment, exactly one wins.
func TestOnlyOneWins(t *testing.T) {
	t.Parallel()
	w, ctx := newWorld(t)
	race := func(what string, lost func(error) bool, run func(i int) error) (winner int) {
		t.Helper()
		const attempts = 6
		errs := make([]error, attempts)
		start := make(chan struct{})
		var finished sync.WaitGroup
		for i := range attempts {
			finished.Go(func() {
				<-start
				errs[i] = run(i)
			})
		}
		close(start)
		finished.Wait()
		won := 0
		for i, err := range errs {
			if err == nil {
				winner = i
				won++
			} else if !lost(err) {
				t.Errorf("%s: unexpected err %v", what, err)
			}
		}
		if won != 1 {
			t.Errorf("%s: %d attempts succeeded; want 1", what, won)
		}
		return winner
	}

	links := make([]Link, 6)
	i := race("invite one address", func(err error) bool {
		var invalid input.Invalid
		return errors.As(err, &invalid) && invalid["email"] == input.Taken
	}, func(i int) (err error) {
		links[i], err = w.Invite(ctx, w.as(authz.DepartmentAdmin), w.intern("omar@acme.test"))
		return err
	})
	password := func(i int) string { return fmt.Sprintf("the password of %d", i) }
	winner := race("use one link", func(err error) bool { return errors.Is(err, ErrBadLink) }, func(n int) error {
		return w.Join(ctx, links[i].Token, password(n))
	})
	if _, _, err := auth.NewSessions(w.DB.DB).SignIn(ctx, "omar@acme.test", password(winner), auth.Client{}, ""); err != nil {
		t.Errorf("the winner cannot sign in: %v", err)
	}
}

func TestCreateAndListCohorts(t *testing.T) {
	t.Parallel()
	w, ctx := newWorld(t)
	w.Exec(t, `DELETE FROM cohorts`)
	good := NewCohort{Name: " دفعة الربيع ", Department: authz.FormatID(w.backend), StartsOn: "2027-02-01", EndsOn: "2027-04-30"}
	admin := w.as(authz.DepartmentAdmin)
	change := func(f func(*NewCohort)) NewCohort {
		in := good
		f(&in)
		return in
	}

	first, err := w.CreateCohort(ctx, admin, good)
	if err != nil {
		t.Fatal(err)
	}
	w.expect(t, `SELECT c.name || ' ' || starts_on || ' ' || ends_on || ' ' || u.display_name || ' ' || (SELECT string_agg(day_offset::text, ',' ORDER BY day_offset) FROM cohort_checkpoints)
		FROM cohorts c JOIN users u ON u.id = created_by`, "دفعة الربيع 2027-02-01 2027-04-30 Mona 30,60,90")
	w.expect(t, `SELECT action || ' ' || target_kind || ' ' || (target_id = $1::text::uuid) FROM audit_events`, "cohort.change cohort true", authz.FormatID(first))

	for name, tc := range map[string]struct {
		in   NewCohort
		want input.Invalid
	}{
		"empty":               {NewCohort{}, input.Invalid{"name": "required", "department_id": "required", "starts_on": "required", "ends_on": "required"}},
		"the same name":       {good, input.Invalid{"name": "taken"}},
		"ends before it does": {change(func(c *NewCohort) { c.EndsOn = "2027-01-31" }), input.Invalid{"ends_on": "invalid"}},
		"too long":            {change(func(c *NewCohort) { c.EndsOn = "2032-02-06" }), input.Invalid{"ends_on": "too_long"}},
		"no such day":         {change(func(c *NewCohort) { c.StartsOn = "2027-02-30" }), input.Invalid{"starts_on": "invalid"}},
		"another order":       {change(func(c *NewCohort) { c.StartsOn = "01/02/2027" }), input.Invalid{"starts_on": "invalid"}},
		"year 27":             {change(func(c *NewCohort) { c.StartsOn = "0027-02-01" }), input.Invalid{"starts_on": "invalid"}},
	} {
		_, err := w.CreateCohort(ctx, admin, tc.in)
		var got input.Invalid
		if !errors.As(err, &got) || !maps.Equal(got, tc.want) {
			t.Errorf("%s: err %v (%v); want %v", name, err, got, tc.want)
		}
	}
	for name, caller := range map[string]authz.Caller{
		"nobody": {}, "a mentor": w.as(authz.Mentor), "a system administrator": w.as(authz.SystemAdmin), "HR of another department": w.in(w.sales, authz.HRAdmin),
	} {
		if _, err := w.CreateCohort(ctx, caller, change(func(c *NewCohort) { c.Name = "Other" })); !errors.Is(err, authz.ErrForbidden) {
			t.Errorf("%s: err %v; want ErrForbidden", name, err)
		}
	}
	// The longest and the shortest that are allowed.
	for name, end := range map[string]string{"Five years": "2032-02-05", "One day": "2027-02-01"} {
		if _, err := w.CreateCohort(ctx, admin, change(func(c *NewCohort) { c.Name, c.EndsOn = name, end })); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := w.CreateCohort(ctx, w.in(w.sales, authz.HRAdmin), change(func(c *NewCohort) {
		c.Department, c.StartsOn = authz.FormatID(w.sales), "2027-03-01" // the same name in another department
	})); err != nil {
		t.Fatal(err)
	}

	names := func(caller authz.Caller) string {
		t.Helper()
		cohorts, err := w.Cohorts(ctx, caller)
		if err != nil {
			t.Fatal(err)
		}
		list := ""
		for _, c := range cohorts {
			list += fmt.Sprintf("%s %s %s; ", c.Name, c.StartsOn.Format(time.DateOnly), c.EndsOn.Format(time.DateOnly))
		}
		return list
	}
	if got := names(w.in(w.sales, authz.HRAdmin)); got != "دفعة الربيع 2027-03-01 2027-04-30; " {
		t.Errorf("Sales sees %s", got)
	}
	if got := len(names(admin)); got == 0 || len(names(w.in(w.sales, authz.DepartmentAdmin))) >= got {
		t.Errorf("Backend sees %s", names(admin))
	}
	for name, caller := range map[string]authz.Caller{"nobody": {}, "a mentor": w.as(authz.Mentor), "a system administrator": w.as(authz.SystemAdmin)} {
		if _, err := w.Cohorts(ctx, caller); !errors.Is(err, authz.ErrForbidden) {
			t.Errorf("%s lists cohorts: err %v; want ErrForbidden", name, err)
		}
	}
}

func TestTheDayAnInternJoins(t *testing.T) {
	t.Parallel()
	w, _ := newWorld(t)
	future := w.intern("later@acme.test")
	future.Cohort = authz.FormatID(w.cohort(t, w.backend, 20, 90))
	w.invite(t, future)
	w.expect(t, `SELECT (joined_on = c.starts_on)::text FROM memberships m JOIN cohorts c ON c.id = cohort_id`, "true")
	// These two zones are never on the same day.
	for email, zone := range map[string]string{"east@acme.test": "Pacific/Kiritimati", "west@acme.test": "Etc/GMT+12"} {
		w.Exec(t, `UPDATE installation SET time_zone = $1`, zone)
		w.invite(t, w.intern(email))
		w.expect(t, `SELECT (joined_on = (now() AT TIME ZONE $1)::date)::text FROM memberships m JOIN users u ON u.id = user_id WHERE email = $2`, "true", zone, email)
	}
}
