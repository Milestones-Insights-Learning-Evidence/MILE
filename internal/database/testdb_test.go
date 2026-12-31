package database

import (
	"context"
	"log/slog"
	"net/url"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/dbtest"
)

// The integration tests need a PostgreSQL server; dbtest.RequireServer lists
// the URLs they are given. Each test creates its own throwaway database.

const testTimeout = dbtest.Timeout

// testDB is one throwaway database and the URLs that reach it as each role.
type testDB struct {
	name                                    string
	admin, app, migrator, retention, backup string
}

// newTestDB creates an empty database that is dropped when the test ends.
func newTestDB(t *testing.T) testDB {
	t.Helper()
	db := dbtest.New(t)
	return testDB{name: db.Name, admin: db.Admin, app: db.App, migrator: db.Migrator, retention: db.Retention, backup: db.Backup}
}

// newTestRole creates a login role in the given group roles (a comma-separated
// list) and returns a URL that connects as it to db. The role is dropped when
// the test ends, after the connections the test opened are closed.
func newTestRole(t *testing.T, db testDB, groups string) string {
	t.Helper()
	s := dbtest.RequireServer(t)
	ctx := testContext(t)
	name, password := "mile_test_role_"+dbtest.RandomHex(8), dbtest.RandomHex(16)
	admin := connect(t, ctx, s.Admin)
	if _, err := admin.Exec(ctx, "CREATE ROLE "+name+" LOGIN PASSWORD '"+password+"' IN ROLE "+groups); err != nil {
		t.Fatalf("create test role: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
		defer cancel()
		conn, err := pgx.Connect(ctx, s.Admin)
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

func testContext(t *testing.T) context.Context { return dbtest.Context(t) }

func discardLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }
