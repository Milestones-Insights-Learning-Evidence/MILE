package database

import (
	"strings"
	"testing"
)

const rolePrefix = `MILE_DATABASE_URL connects as "`
const roleAdvice = "serve must connect as the application role (mile_app, created by db/roles.sql)"

func TestCheckRuntimeRole(t *testing.T) {
	app := RoleInfo{User: "mile_app", Runtime: true, RolesInstalled: true}
	if err := CheckRuntimeRole(app); err != nil {
		t.Fatalf("the application role was refused: %v", err)
	}

	with := func(change func(*RoleInfo)) RoleInfo {
		r := app
		change(&r)
		return r
	}
	for _, tc := range []struct {
		name    string
		role    RoleInfo
		want    []string
		notWant []string
	}{
		{
			name: "superuser",
			// A superuser passes every membership test; only that reason is named.
			role:    RoleInfo{User: "postgres", Superuser: true, OwnsDatabase: true, OwnsTables: true, Runtime: true, Retention: true, Backup: true, RolesInstalled: true},
			want:    []string{`"postgres", which is a superuser;`},
			notWant: []string{"owns", "mile_retention", "mile_backup", "not a member"},
		},
		{
			name:    "owner",
			role:    RoleInfo{User: "mile_migrator", OwnsDatabase: true, OwnsTables: true, RolesInstalled: true},
			want:    []string{`"mile_migrator"`, "owns the database (it is the migration role or a member of it)", "is not a member of mile_runtime"},
			notWant: []string{"owns tables", "superuser"},
		},
		{
			name: "owns tables",
			role: with(func(r *RoleInfo) { r.User, r.OwnsTables = "table_owner", true }),
			want: []string{`"table_owner", which owns tables;`},
		},
		{
			name: "retention member",
			role: with(func(r *RoleInfo) { r.Retention = true }),
			want: []string{`"mile_app", which is a member of mile_retention;`},
		},
		{
			name: "backup member",
			role: with(func(r *RoleInfo) { r.Backup = true }),
			want: []string{`"mile_app", which is a member of mile_backup;`},
		},
		{
			name: "several problems",
			role: with(func(r *RoleInfo) { r.Retention, r.Backup, r.Runtime = true, true, false }),
			want: []string{"is a member of mile_retention, is a member of mile_backup, is not a member of mile_runtime;"},
		},
		{
			name: "not a runtime member",
			role: with(func(r *RoleInfo) { r.User, r.Runtime = "someone", false }),
			want: []string{`"someone", which is not a member of mile_runtime;`},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckRuntimeRole(tc.role)
			if err == nil {
				t.Fatal("the role was accepted")
			}
			msg := err.Error()
			if !strings.HasPrefix(msg, rolePrefix) || !strings.HasSuffix(msg, roleAdvice) {
				t.Errorf("error %q does not name the setting, the role and the remedy", msg)
			}
			for _, want := range tc.want {
				if !strings.Contains(msg, want) {
					t.Errorf("error %q does not contain %q", msg, want)
				}
			}
			for _, notWant := range tc.notWant {
				if strings.Contains(msg, notWant) {
					t.Errorf("error %q contains %q", msg, notWant)
				}
			}
		})
	}

	err := CheckRuntimeRole(RoleInfo{User: "mile_app", Runtime: true})
	if err == nil || !strings.Contains(err.Error(), "run db/roles.sql, then `mile migrate`") {
		t.Errorf("roles not installed: err = %v; want the instruction to run db/roles.sql", err)
	}
}

// TestRuntimeRoleOnTheServer asks the real server who each role is.
func TestRuntimeRoleOnTheServer(t *testing.T) {
	t.Parallel()
	db := migratedTestDB(t)
	for _, tc := range []struct {
		name string
		url  func(t *testing.T) string
		want string // "" means accepted
	}{
		{"mile_app", func(*testing.T) string { return db.app }, ""},
		{"mile_migrator", func(*testing.T) string { return db.migrator }, `connects as "mile_migrator", which owns the database`},
		{"superuser", func(*testing.T) string { return db.admin }, "which is a superuser;"},
		{"runtime and retention", func(t *testing.T) string { return newTestRole(t, db, "mile_runtime, mile_retention") }, "which is a member of mile_retention;"},
		{"runtime and backup", func(t *testing.T) string { return newTestRole(t, db, "mile_runtime, mile_backup") }, "which is a member of mile_backup;"},
		{"backup only", func(t *testing.T) string { return newTestRole(t, db, "mile_backup") }, "is a member of mile_backup, is not a member of mile_runtime;"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := testContext(t)
			role, err := InspectRole(ctx, connect(t, ctx, tc.url(t)))
			if err != nil {
				t.Fatal(err)
			}
			if !role.RolesInstalled || role.ServerVersion == "" {
				t.Errorf("InspectRole = %+v; want the roles installed and a server version", role)
			}
			err = CheckRuntimeRole(role)
			switch {
			case tc.want == "" && err != nil:
				t.Fatalf("refused: %v", err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Fatalf("err = %v; want it to contain %q", err, tc.want)
			}
		})
	}
}
