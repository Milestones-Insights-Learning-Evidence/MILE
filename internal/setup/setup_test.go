package setup

import (
	"errors"
	"maps"
	"strings"
	"sync"
	"testing"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/auth"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/authz"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/dbtest"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/dbtest/migrated"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/input"
)

const secret = "0123456789abcdef0123456789abcdef"

func administrator() Administrator {
	return Administrator{Name: "منى", Email: " Mona@Acme.Test ", Password: "correct horse battery"}
}

func organisation() Organisation {
	return Organisation{Name: " Acme ", Department: "Backend", TimeZone: "Africa/Cairo", WorkingDays: []int{4, 0, 1, 2, 3}}
}

// withAdministrator does the first step and returns the new person as a caller.
func withAdministrator(t *testing.T, db migrated.DB) authz.Caller {
	t.Helper()
	ctx := dbtest.Context(t)
	if err := New(db.DB, secret).CreateAdministrator(ctx, secret, administrator()); err != nil {
		t.Fatal(err)
	}
	caller := authz.Caller{Grants: []authz.Grant{{Role: authz.SystemAdmin}}}
	if err := db.Pool().QueryRow(ctx, `SELECT id FROM users`).Scan(&caller.ID); err != nil {
		t.Fatal(err)
	}
	return caller
}

func TestCreateAdministrator(t *testing.T) {
	t.Parallel()
	db := migrated.New(t)
	ctx := dbtest.Context(t)
	s := New(db.DB, secret)

	if needed, err := s.NeedsAdministrator(ctx); err != nil || !needed {
		t.Fatalf("a fresh database: needed %v, err %v", needed, err)
	}
	if err := New(db.DB, "").CreateAdministrator(ctx, "", administrator()); !errors.Is(err, ErrNoSecret) {
		t.Errorf("a server with no secret: err %v; want ErrNoSecret", err)
	}
	for _, wrong := range []string{"", secret[:31], secret + "0"} {
		if err := s.CreateAdministrator(ctx, wrong, administrator()); !errors.Is(err, ErrWrongSecret) {
			t.Errorf("secret %q: err %v; want ErrWrongSecret", wrong, err)
		}
	}
	bad := administrator()
	bad.Email = ""
	var invalid input.Invalid
	if err := s.CreateAdministrator(ctx, secret, bad); !errors.As(err, &invalid) {
		t.Errorf("no email: err %v; want Invalid", err)
	}
	if n := db.Text(t, `SELECT (SELECT count(*) FROM installation) || ' ' || (SELECT count(*) FROM users)`); n != "0 0" {
		t.Fatalf("the refused attempts left installations and users: %s", n)
	}

	if err := s.CreateAdministrator(ctx, secret, administrator()); err != nil {
		t.Fatal(err)
	}
	for sql, want := range map[string]string{
		`SELECT display_name || ' ' || email || ' ' || state FROM users`:  "منى mona@acme.test active",
		`SELECT string_agg(role::text, ' ') FROM user_roles`:              "system_admin",
		`SELECT count(*) || ' ' || count(actor_user_id) FROM role_events`: "1 0",
		`SELECT a.action || ' ' || a.outcome || ' ' || (a.target_id = i.id) || ' ' || (a.actor_user_id = u.id)
		   FROM audit_events a, installation i, users u`: "installation.setup ok true true",
	} {
		if got := db.Text(t, sql); got != want {
			t.Errorf("%s\n got %q; want %q", sql, got, want)
		}
	}
	hash := db.Text(t, `SELECT password_hash FROM users`)
	if match, _, err := auth.VerifyPassword(ctx, administrator().Password, hash); err != nil || !match {
		t.Errorf("the administrator's password does not match: %v, err %v", match, err)
	}

	// The step is over, for this process and for one that starts now. The
	// organisation is still missing.
	for name, after := range map[string]*Service{"the same server": s, "a restarted server": New(db.DB, secret), "one without the secret": New(db.DB, "")} {
		if needed, err := after.NeedsAdministrator(ctx); err != nil || needed {
			t.Errorf("%s: needed %v, err %v", name, needed, err)
		}
		if err := after.CreateAdministrator(ctx, secret, administrator()); !errors.Is(err, ErrDone) {
			t.Errorf("%s: err %v; want ErrDone", name, err)
		}
		if needed, err := after.NeedsOrganisation(ctx); err != nil || !needed {
			t.Errorf("%s: needs an organisation %v, err %v; want true", name, needed, err)
		}
	}
}

func TestCreateOrganisation(t *testing.T) {
	t.Parallel()
	db := migrated.New(t)
	ctx := dbtest.Context(t)
	caller := withAdministrator(t, db)
	s := New(db.DB, "") // the second step does not use the secret

	for name, other := range map[string]authz.Caller{
		"nobody":              {},
		"an HR administrator": {ID: caller.ID, Grants: []authz.Grant{{Role: authz.HRAdmin}}},
	} {
		if err := s.CreateOrganisation(ctx, other, organisation()); err == nil || errors.Is(err, ErrDone) {
			t.Errorf("%s: err %v; want a refusal", name, err)
		}
	}
	bad := organisation()
	bad.TimeZone = "Cairo"
	var invalid input.Invalid
	if err := s.CreateOrganisation(ctx, caller, bad); !errors.As(err, &invalid) {
		t.Errorf("a bad time zone: err %v; want Invalid", err)
	}
	if n := db.Text(t, `SELECT count(*)::text FROM organisations`); n != "0" {
		t.Fatalf("the refused attempts left %s organisations", n)
	}

	if err := s.CreateOrganisation(ctx, caller, organisation()); err != nil {
		t.Fatal(err)
	}
	for sql, want := range map[string]string{
		`SELECT time_zone || ' ' || working_days::text FROM installation`:                                  "Africa/Cairo {0,1,2,3,4}",
		`SELECT o.name || '/' || d.name FROM departments d JOIN organisations o ON o.id = organisation_id`: "Acme/Backend",
		`SELECT string_agg(r.role || ':' || coalesce(d.name, 'all'), ' ' ORDER BY r.role)
		   FROM user_roles r LEFT JOIN departments d ON d.id = r.department_id`: "department_admin:Backend hr_admin:Backend system_admin:all",
		`SELECT string_agg(a.action || ' ' || a.target_kind, ', ' ORDER BY seq) FROM audit_events a`:                                "installation.setup installation, installation.setup organisation",
		`SELECT count(*)::text FROM audit_events a JOIN organisations o ON o.id = a.target_id JOIN users u ON u.id = actor_user_id`: "1",
	} {
		if got := db.Text(t, sql); got != want {
			t.Errorf("%s\n got %q; want %q", sql, got, want)
		}
	}
	for name, after := range map[string]*Service{"the same server": s, "a restarted server": New(db.DB, "")} {
		if needed, err := after.NeedsOrganisation(ctx); err != nil || needed {
			t.Errorf("%s: needed %v, err %v", name, needed, err)
		}
		if err := after.CreateOrganisation(ctx, caller, organisation()); !errors.Is(err, ErrDone) {
			t.Errorf("%s: err %v; want ErrDone", name, err)
		}
	}
}

// Of several attempts at the same moment, one wins and the others are told so.
// Each has a server of its own, as two replicas would.
func TestEachStepHappensOnce(t *testing.T) {
	t.Parallel()
	db := migrated.New(t)
	ctx := dbtest.Context(t)
	race := func(step string, run func(*Service) error) {
		t.Helper()
		const attempts = 6
		errs := make([]error, attempts)
		var ready, finished sync.WaitGroup
		start := make(chan struct{})
		for i := range attempts {
			ready.Add(1)
			finished.Go(func() {
				s := New(db.DB, secret)
				ready.Done()
				<-start
				errs[i] = run(s)
			})
		}
		ready.Wait()
		close(start)
		finished.Wait()
		won := 0
		for _, err := range errs {
			if err == nil {
				won++
			} else if !errors.Is(err, ErrDone) {
				t.Errorf("%s: err %v; want nil or ErrDone", step, err)
			}
		}
		if won != 1 {
			t.Errorf("%s: %d attempts succeeded; want 1", step, won)
		}
	}
	race("administrator", func(s *Service) error { return s.CreateAdministrator(ctx, secret, administrator()) })
	caller := authz.Caller{Grants: []authz.Grant{{Role: authz.SystemAdmin}}}
	if err := db.Pool().QueryRow(ctx, `SELECT id FROM users`).Scan(&caller.ID); err != nil {
		t.Fatal(err)
	}
	race("organisation", func(s *Service) error { return s.CreateOrganisation(ctx, caller, organisation()) })
	if got := db.Text(t, `SELECT (SELECT count(*) FROM users) || ' ' || (SELECT count(*) FROM organisations) || ' ' || (SELECT count(*) FROM departments) || ' ' || (SELECT count(*) FROM user_roles)`); got != "1 1 1 3" {
		t.Errorf("users, organisations, departments, roles: %s; want 1 1 1 3", got)
	}
}

// A failure late in a step leaves nothing, so the step can be tried again.
func TestAFailedStepLeavesNothing(t *testing.T) {
	t.Parallel()
	db := migrated.New(t)
	ctx := dbtest.Context(t)
	// The address is taken, which the database notices only at the second insert.
	if _, err := db.Pool().Exec(ctx, `INSERT INTO users (display_name, email) VALUES ('Mona', 'mona@acme.test')`); err != nil {
		t.Fatal(err)
	}
	s := New(db.DB, secret)
	if err := s.CreateAdministrator(ctx, secret, administrator()); err == nil || errors.Is(err, ErrDone) {
		t.Fatalf("err %v; want the database's refusal", err)
	}
	if needed, err := s.NeedsAdministrator(ctx); err != nil || !needed {
		t.Errorf("needs an administrator %v, err %v; the step must still be possible", needed, err)
	}

	// The caller does not exist, which the database notices at the role.
	stranger := authz.Caller{ID: authz.ID{1}, Grants: []authz.Grant{{Role: authz.SystemAdmin}}}
	if err := s.CreateOrganisation(ctx, stranger, organisation()); err == nil || errors.Is(err, ErrDone) {
		t.Fatalf("err %v; want the database's refusal", err)
	}
	if got := db.Text(t, `SELECT (SELECT count(*) FROM organisations) || ' ' || (SELECT count(*) FROM departments)`); got != "0 0" {
		t.Errorf("organisations, departments: %s; want none", got)
	}
	if needed, err := s.NeedsOrganisation(ctx); err != nil || !needed {
		t.Errorf("needs an organisation %v, err %v; the step must still be possible", needed, err)
	}
}

func TestAdministratorRules(t *testing.T) {
	long := strings.Repeat("a", 201)
	for name, tc := range map[string]struct {
		change func(*Administrator)
		want   input.Invalid
	}{
		"good":                 {func(*Administrator) {}, input.Invalid{}},
		"empty":                {func(in *Administrator) { *in = Administrator{} }, input.Invalid{"name": "required", "email": "required", "password": "required"}},
		"long name":            {func(in *Administrator) { in.Name = long }, input.Invalid{"name": "too_long"}},
		"no @":                 {func(in *Administrator) { in.Email = "mona" }, input.Invalid{"email": "invalid"}},
		"a name with an email": {func(in *Administrator) { in.Email = "Mona <mona@acme.test>" }, input.Invalid{"email": "invalid"}},
		"two addresses":        {func(in *Administrator) { in.Email = "a@acme.test, b@acme.test" }, input.Invalid{"email": "invalid"}},
		"a long address":       {func(in *Administrator) { in.Email = long + long + "@acme.test" }, input.Invalid{"email": "too_long"}},
		"short password":       {func(in *Administrator) { in.Password = "short" }, input.Invalid{"password": "too_short"}},
		"long password":        {func(in *Administrator) { in.Password = strings.Repeat("a", 1025) }, input.Invalid{"password": "too_long"}},
		"password not text":    {func(in *Administrator) { in.Password = strings.Repeat("\xff", 12) }, input.Invalid{"password": "invalid"}},
	} {
		in := administrator()
		tc.change(&in)
		if _, got := in.clean(); !maps.Equal(got, tc.want) {
			t.Errorf("%s: %v; want %v", name, got, tc.want)
		}
	}
}

func TestOrganisationRules(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*Organisation)
		want   input.Invalid
	}{
		"good":               {func(*Organisation) {}, input.Invalid{}},
		"200 Arabic letters": {func(in *Organisation) { in.Department = strings.Repeat("ع", 200) }, input.Invalid{}},
		"one working day":    {func(in *Organisation) { in.WorkingDays = []int{6} }, input.Invalid{}},
		"UTC":                {func(in *Organisation) { in.TimeZone = "UTC" }, input.Invalid{}},
		"empty":              {func(in *Organisation) { *in = Organisation{} }, input.Invalid{"organisation": "required", "department": "required", "time_zone": "required", "working_days": "required"}},
		"only spaces":        {func(in *Organisation) { in.Name = " \t " }, input.Invalid{"organisation": "required"}},
		"a line break":       {func(in *Organisation) { in.Department = "Back\nend" }, input.Invalid{"department": "invalid"}},
		"a zero byte":        {func(in *Organisation) { in.Department = "Back\x00end" }, input.Invalid{"department": "invalid"}},
		"no such zone":       {func(in *Organisation) { in.TimeZone = "Africa/Atlantis" }, input.Invalid{"time_zone": "invalid"}},
		"the server's zone":  {func(in *Organisation) { in.TimeZone = "Local" }, input.Invalid{"time_zone": "invalid"}},
		"a path as a zone":   {func(in *Organisation) { in.TimeZone = "../../etc/passwd" }, input.Invalid{"time_zone": "invalid"}},
		"day 7":              {func(in *Organisation) { in.WorkingDays = []int{1, 7} }, input.Invalid{"working_days": "invalid"}},
		"day -1":             {func(in *Organisation) { in.WorkingDays = []int{-1, 2} }, input.Invalid{"working_days": "invalid"}},
		"a day twice":        {func(in *Organisation) { in.WorkingDays = []int{1, 2, 1} }, input.Invalid{"working_days": "invalid"}},
	} {
		in := organisation()
		tc.change(&in)
		if _, got := in.clean(); !maps.Equal(got, tc.want) {
			t.Errorf("%s: %v; want %v", name, got, tc.want)
		}
	}
}
