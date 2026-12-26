package database

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// The integration tests need a PostgreSQL server on which db/roles.sql has
// run. They are given five URLs:
//
//	MILE_TEST_DATABASE_ADMIN_URL  a superuser on the `postgres` maintenance database
//	MILE_DATABASE_URL             the application role, mile_app
//	MILE_DATABASE_MIGRATOR_URL    the owner role, mile_migrator
//	MILE_TEST_DATABASE_RETENTION_URL  the retention role, mile_retention_job
//	MILE_TEST_DATABASE_BACKUP_URL     the backup role, mile_backup_job
//
// Each test creates its own throwaway database and drops it afterwards; the
// database name in the last four URLs is replaced with it. Without the admin URL
// the tests are skipped, unless MILE_TEST_REQUIRE_DATABASE=1 (CI), where a
// silent skip would hide that nothing ran.

// testTimeout bounds every integration test, so a hung server fails the test
// instead of the whole run.
const testTimeout = 60 * time.Second

// testServer holds the URLs of the server the integration tests use.
type testServer struct {
	admin, app, migrator, retention, backup string
}

func requireServer(t *testing.T) testServer {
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
	s := testServer{admin: admin}
	for name, value := range map[string]*string{
		"MILE_DATABASE_URL":                &s.app,
		"MILE_DATABASE_MIGRATOR_URL":       &s.migrator,
		"MILE_TEST_DATABASE_RETENTION_URL": &s.retention,
		"MILE_TEST_DATABASE_BACKUP_URL":    &s.backup,
	} {
		if *value = os.Getenv(name); *value == "" {
			t.Fatalf("MILE_TEST_DATABASE_ADMIN_URL is set, so %s must be too (see deploy/dev.env)", name)
		}
	}
	return s
}

// testDB is one throwaway database and the URLs that reach it as each role.
type testDB struct {
	name                                    string
	admin, app, migrator, retention, backup string
}

// newTestDB creates an empty database the way db/roles.sql creates `mile`:
// owned by mile_migrator, connectable only by the three group roles.
func newTestDB(t *testing.T) testDB {
	t.Helper()
	s := requireServer(t)
	name := "mile_test_" + randomHex(t, 8)
	ctx := testContext(t)
	admin := connect(t, ctx, s.admin)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name+" OWNER mile_migrator TEMPLATE template0"); err != nil {
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		// t.Context is already cancelled when cleanups run.
		ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
		defer cancel()
		conn, err := pgx.Connect(ctx, s.admin)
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
	return testDB{
		name:      name,
		admin:     withDatabase(t, s.admin, name),
		app:       withDatabase(t, s.app, name),
		migrator:  withDatabase(t, s.migrator, name),
		retention: withDatabase(t, s.retention, name),
		backup:    withDatabase(t, s.backup, name),
	}
}

// newTestRole creates a login role in the given group roles (a comma-separated
// list) and returns a URL that connects as it to db. The role is dropped when
// the test ends, after the connections the test opened are closed.
func newTestRole(t *testing.T, db testDB, groups string) string {
	t.Helper()
	s := requireServer(t)
	ctx := testContext(t)
	name, password := "mile_test_role_"+randomHex(t, 8), randomHex(t, 16)
	admin := connect(t, ctx, s.admin)
	if _, err := admin.Exec(ctx, "CREATE ROLE "+name+" LOGIN PASSWORD '"+password+"' IN ROLE "+groups); err != nil {
		t.Fatalf("create test role: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
		defer cancel()
		conn, err := pgx.Connect(ctx, s.admin)
		if err != nil {
			t.Errorf("drop test role %s: %v", name, err)
			return
		}
		defer conn.Close(ctx)
		if _, err := conn.Exec(ctx, "DROP ROLE IF EXISTS "+name); err != nil {
			t.Errorf("drop test role %s: %v", name, err)
		}
	})
	u, err := url.Parse(db.app)
	if err != nil {
		t.Fatal("MILE_DATABASE_URL could not be parsed")
	}
	u.User = url.UserPassword(name, password)
	return u.String()
}

// connect opens a single connection that is closed when the test ends.
func connect(t *testing.T, ctx context.Context, rawURL string) *pgx.Conn {
	t.Helper()
	conn, err := Connect(ctx, rawURL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = conn.Close(ctx)
	})
	return conn
}

// migratedTestDB returns a new database at the newest schema version.
func migratedTestDB(t *testing.T) testDB {
	t.Helper()
	db := newTestDB(t)
	ctx := testContext(t)
	if _, _, err := Migrate(ctx, connect(t, ctx, db.migrator), discardLogger()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	t.Cleanup(cancel)
	return ctx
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

func randomHex(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

func discardLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }
