// Package migrated gives integration tests a throwaway database at the newest
// schema version, opened as the application role. Package database cannot use it,
// because it imports that package; its tests use dbtest directly.
package migrated

import (
	"context"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/database"
	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/dbtest"
)

// DB is what MILE itself would use, and Admin a superuser's connection, to
// arrange what the application role is not allowed to.
type DB struct {
	*database.DB
	Admin *pgx.Conn
}

// New returns the database. It is dropped when the test ends.
func New(t *testing.T) DB {
	t.Helper()
	test := dbtest.New(t)
	ctx := dbtest.Context(t)
	owner, err := database.Connect(ctx, test.Migrator)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close(ctx)
	if _, _, err := database.Migrate(ctx, owner, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(ctx, test.App, database.PoolOptions{MaxConns: 8})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	admin, err := database.Connect(ctx, test.Admin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	return DB{DB: db, Admin: admin}
}

// Text returns the one text value of a query.
func (db DB) Text(t *testing.T, sql string, args ...any) string {
	t.Helper()
	var value string
	if err := db.Admin.QueryRow(dbtest.Context(t), sql, args...).Scan(&value); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return value
}

// Exec runs a statement as the superuser.
func (db DB) Exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := db.Admin.Exec(dbtest.Context(t), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}
