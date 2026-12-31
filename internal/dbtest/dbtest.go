// Package dbtest gives integration tests a throwaway database. It does not
// import package database, so that package's own tests can use it too.
package dbtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// Timeout bounds every integration test, so a hung server fails the test
// instead of the whole run.
const Timeout = 60 * time.Second

// Server holds the URLs of the server the integration tests use.
type Server struct {
	Admin, App, Migrator, Retention, Backup string
}

// RequireServer reads the five URLs of a PostgreSQL server on which
// db/roles.sql has run:
//
//	MILE_TEST_DATABASE_ADMIN_URL      a superuser on the `postgres` maintenance database
//	MILE_DATABASE_URL                 the application role, mile_app
//	MILE_DATABASE_MIGRATOR_URL        the owner role, mile_migrator
//	MILE_TEST_DATABASE_RETENTION_URL  the retention role, mile_retention_job
//	MILE_TEST_DATABASE_BACKUP_URL     the backup role, mile_backup_job
//
// Without the admin URL the test is skipped, unless MILE_TEST_REQUIRE_DATABASE=1
// (CI), where a silent skip would hide that nothing ran.
func RequireServer(t *testing.T) Server {
	t.Helper()
	admin := os.Getenv("MILE_TEST_DATABASE_ADMIN_URL")
	if admin == "" {
		const how = "MILE_TEST_DATABASE_ADMIN_URL is not set. Start the development database with `make db-up` " +
			"and load deploy/dev.env (set -a; . deploy/dev.env; set +a)"
		if os.Getenv("MILE_TEST_REQUIRE_DATABASE") == "1" {
			t.Fatal(how + "; MILE_TEST_REQUIRE_DATABASE=1 forbids skipping the database tests")
		}
		t.Skip(how + " to run the database integration tests")
	}
	s := Server{Admin: admin}
	for name, value := range map[string]*string{
		"MILE_DATABASE_URL":                &s.App,
		"MILE_DATABASE_MIGRATOR_URL":       &s.Migrator,
		"MILE_TEST_DATABASE_RETENTION_URL": &s.Retention,
		"MILE_TEST_DATABASE_BACKUP_URL":    &s.Backup,
	} {
		if *value = os.Getenv(name); *value == "" {
			t.Fatalf("MILE_TEST_DATABASE_ADMIN_URL is set, so %s must be too (see deploy/dev.env)", name)
		}
	}
	return s
}

// DB is one throwaway database and the URLs that reach it as each role.
type DB struct {
	Name                                    string
	Admin, App, Migrator, Retention, Backup string
}

// New creates an empty database the way db/roles.sql creates `mile`: owned by
// mile_migrator, connectable only by the three group roles. The database is
// dropped when the test ends.
func New(t *testing.T) DB {
	t.Helper()
	s := RequireServer(t)
	name := "mile_test_" + RandomHex(8)
	ctx := Context(t)
	admin, err := pgx.Connect(ctx, s.Admin)
	if err != nil {
		t.Fatalf("connect as the administrator: %v", err)
	}
	defer admin.Close(ctx)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name+" OWNER mile_migrator TEMPLATE template0"); err != nil {
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		// t.Context is already cancelled when cleanups run.
		ctx, cancel := context.WithTimeout(context.Background(), Timeout)
		defer cancel()
		conn, err := pgx.Connect(ctx, s.Admin)
		if err != nil {
			t.Errorf("drop test database %s: %v", name, err)
			return
		}
		defer conn.Close(ctx)
		if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)"); err != nil {
			t.Errorf("drop test database %s: %v", name, err)
		}
	})
	// The three statements db/roles.sql runs for `mile`. Identifiers cannot be
	// bound parameters; name is generated above, never input.
	for _, statement := range []string{
		"SET ROLE mile_migrator",
		"REVOKE ALL ON DATABASE " + name + " FROM PUBLIC",
		"GRANT CONNECT ON DATABASE " + name + " TO mile_runtime, mile_retention, mile_backup",
		"RESET ROLE",
	} {
		if _, err := admin.Exec(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	return DB{
		Name:      name,
		Admin:     withDatabase(t, s.Admin, name),
		App:       withDatabase(t, s.App, name),
		Migrator:  withDatabase(t, s.Migrator, name),
		Retention: withDatabase(t, s.Retention, name),
		Backup:    withDatabase(t, s.Backup, name),
	}
}

// Context returns a context that ends with the test, or after Timeout.
func Context(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), Timeout)
	t.Cleanup(cancel)
	return ctx
}

// RandomHex returns n random bytes as hexadecimal digits.
func RandomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b) // never fails: it ends the program instead
	return hex.EncodeToString(b)
}

// withDatabase replaces the database name in a postgres:// URL.
func withDatabase(t *testing.T, rawURL, name string) string {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		// Never print the URL: it holds a password.
		t.Fatal("a database URL could not be parsed")
	}
	u.Path = "/" + name
	u.RawPath = ""
	return u.String()
}
