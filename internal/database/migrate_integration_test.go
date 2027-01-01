package database

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestMigrateAFreshDatabaseThenNothing(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	ctx := testContext(t)
	embedded, err := Migrations()
	if err != nil {
		t.Fatal(err)
	}
	conn := connect(t, ctx, db.migrator)

	version, applied, err := Migrate(ctx, conn, discardLogger())
	if err != nil || version != len(embedded) || applied != len(embedded) {
		t.Fatalf("first run: version %d, applied %d, err %v; want %d, %d, nil", version, applied, err, len(embedded), len(embedded))
	}
	version, applied, err = Migrate(ctx, conn, discardLogger())
	if err != nil || version != len(embedded) || applied != 0 {
		t.Fatalf("second run: version %d, applied %d, err %v; want %d, 0, nil", version, applied, err, len(embedded))
	}

	history, err := readApplied(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != len(embedded) {
		t.Fatalf("schema_migrations has %d rows; want %d", len(history), len(embedded))
	}
	for i, m := range embedded {
		h := history[i]
		if h.version != m.Version || h.name != m.Name || !bytes.Equal(h.checksum, m.Checksum[:]) {
			t.Errorf("row %d is %d %s %x; want %d %s and the embedded checksum", i, h.version, h.name, h.checksum, m.Version, m.Name)
		}
	}

	if err := CheckSchema(ctx, connect(t, ctx, db.app)); err != nil {
		t.Fatalf("CheckSchema as mile_app: %v", err)
	}
}

// Phase 2 gate: every migration can be rolled back with its down file in
// development, leaving nothing behind, and then applied again.
func TestDownMigrationsRollBackEverythingAndMigrateReapplies(t *testing.T) {
	t.Parallel()
	db := migratedTestDB(t)
	ctx := testContext(t)
	downs, err := filepath.Glob("migrations/*.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	embedded, err := Migrations()
	if err != nil {
		t.Fatal(err)
	}
	if len(downs) != len(embedded) {
		t.Fatalf("%d down files for %d migrations", len(downs), len(embedded))
	}
	slices.Reverse(downs)
	conn := connect(t, ctx, db.migrator)
	for _, file := range downs {
		sql, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		// No arguments: pgx uses the simple protocol, which runs every statement.
		if _, err := conn.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("%s: %v", filepath.Base(file), err)
		}
	}

	var leftovers []string
	rows, err := conn.Query(ctx, `
		SELECT 'relation ' || c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public'
		UNION ALL
		SELECT 'function ' || p.proname FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
		WHERE n.nspname = 'public'
		UNION ALL
		SELECT 'type ' || t.typname FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
		WHERE n.nspname = 'public'
		ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	if leftovers, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		t.Fatal(err)
	}
	if len(leftovers) > 0 {
		t.Fatalf("the down migrations left these in schema public: %s", strings.Join(leftovers, ", "))
	}

	version, applied, err := Migrate(ctx, conn, discardLogger())
	if err != nil || version != len(embedded) || applied != len(embedded) {
		t.Fatalf("reapply: version %d, applied %d, err %v; want %d, %d, nil", version, applied, err, len(embedded), len(embedded))
	}
}

// Two `mile migrate` runs started at once, as two replicas of a deployment
// might: the advisory lock makes the second wait, then find nothing to do.
func TestConcurrentMigrateRunsApplyEachMigrationOnce(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	ctx := testContext(t)
	embedded, err := Migrations()
	if err != nil {
		t.Fatal(err)
	}
	conns := []*pgx.Conn{connect(t, ctx, db.migrator), connect(t, ctx, db.migrator)}
	type result struct{ version, applied int }
	results := make([]result, len(conns))
	errs := make([]error, len(conns))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, conn := range conns {
		wg.Go(func() {
			<-start
			results[i].version, results[i].applied, errs[i] = Migrate(ctx, conn, discardLogger())
		})
	}
	close(start)
	wg.Wait()

	total := 0
	for i := range conns {
		if errs[i] != nil {
			t.Fatalf("run %d: %v", i, errs[i])
		}
		if results[i].version != len(embedded) {
			t.Errorf("run %d reached version %d; want %d", i, results[i].version, len(embedded))
		}
		total += results[i].applied
	}
	if total != len(embedded) {
		t.Errorf("the two runs applied %d migrations in all; want %d, each once", total, len(embedded))
	}
	var rows int
	if err := conns[0].QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&rows); err != nil || rows != len(embedded) {
		t.Errorf("schema_migrations has %d rows (err %v); want %d", rows, err, len(embedded))
	}
}

// A migration that fails leaves nothing behind, wherever it fails, and the next
// run continues from the same place (threat model T35).
func TestAFailedMigrationLeavesNothingBehind(t *testing.T) {
	t.Parallel()
	embedded, err := Migrations()
	if err != nil {
		t.Fatal(err)
	}
	const good = `CREATE TABLE half_way (id integer); INSERT INTO half_way VALUES (1);`
	for _, tc := range []struct {
		name   string
		broken Migration
		code   string // the SQLSTATE of the failure
	}{
		{"in the middle of its SQL", testMigration(2, "half_way", good+` SELECT 1/0; CREATE TABLE never_reached (id integer);`), "22012"},
		// The SQL succeeds and the history row is refused: its name breaks the
		// table's CHECK. This fails unless both are in one transaction.
		{"while recording it", testMigration(2, "Not-Allowed", good), "23514"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := newTestDB(t)
			ctx := testContext(t)
			conn := connect(t, ctx, db.migrator)
			after := testMigration(3, "after", `CREATE TABLE after_it (id integer);`)

			version, applied, err := migrate(ctx, conn, discardLogger(), []Migration{embedded[0], tc.broken, after})
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != tc.code || !strings.Contains(err.Error(), "migration 0002_"+tc.broken.Name+" failed and was rolled back") {
				t.Fatalf("err = %v; want SQLSTATE %s from migration 2, rolled back", err, tc.code)
			}
			if version != 1 || applied != 1 {
				t.Errorf("version %d, applied %d; want 1, 1: the migration before the failure stays", version, applied)
			}

			// Look from another connection, which sees only committed work.
			other := connect(t, ctx, db.migrator)
			var leftovers, history int
			if err := other.QueryRow(ctx, `
				SELECT (SELECT count(*) FROM pg_class WHERE relname IN ('half_way', 'never_reached', 'after_it')),
				       (SELECT count(*) FROM schema_migrations)`).Scan(&leftovers, &history); err != nil {
				t.Fatal(err)
			}
			if leftovers != 0 || history != 1 {
				t.Errorf("%d tables left behind and %d history rows; want 0 and 1", leftovers, history)
			}

			// The fixed migration applies over the other connection, so the failed
			// run also released its lock.
			fixed := []Migration{embedded[0], testMigration(2, "half_way", good), after}
			if version, applied, err := migrate(ctx, other, discardLogger(), fixed); err != nil || version != 3 || applied != 2 {
				t.Errorf("after the fix: version %d, applied %d, err %v; want 3, 2, nil", version, applied, err)
			}
		})
	}
}

func testMigration(version int, name, sql string) Migration {
	return Migration{Version: version, Name: name, SQL: sql, Checksum: sha256.Sum256([]byte(sql))}
}

func TestMigrateRefusesAnyRoleButTheOwner(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	for _, tc := range []struct {
		name string
		url  string
		want []string
	}{
		{"superuser", db.admin, []string{"MILE_DATABASE_MIGRATOR_URL connects as", "a superuser", "connect as the owner of the database (mile_migrator"}},
		{"mile_app", db.app, []string{`MILE_DATABASE_MIGRATOR_URL connects as "mile_app", but the database is owned by "mile_migrator"`, "must run as the owner"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := testContext(t)
			conn := connect(t, ctx, tc.url)
			_, applied, err := Migrate(ctx, conn, discardLogger())
			if err == nil || applied != 0 {
				t.Fatalf("Migrate applied %d migrations, err %v; want a refusal", applied, err)
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err, want)
				}
			}
			var exists bool
			if err := conn.QueryRow(ctx, `SELECT to_regclass('public.schema_migrations') IS NOT NULL`).Scan(&exists); err != nil || exists {
				t.Errorf("schema_migrations exists = %v (err %v); a refused run must change nothing", exists, err)
			}
		})
	}
}

func TestADatabaseNewerThanTheBuildIsRefused(t *testing.T) {
	t.Parallel()
	db := migratedTestDB(t)
	ctx := testContext(t)
	conn := connect(t, ctx, db.migrator)
	checksum := bytes.Repeat([]byte{0xab}, 32)
	if _, err := conn.Exec(ctx, `INSERT INTO schema_migrations (version, name, checksum) VALUES (10, 'from_the_future', $1)`, checksum); err != nil {
		t.Fatal(err)
	}

	const want = "0010_from_the_future, which this build of MILE does not know (it knows up to 0009)"
	if _, applied, err := Migrate(ctx, conn, discardLogger()); err == nil || applied != 0 || !strings.Contains(err.Error(), want) {
		t.Errorf("Migrate: applied %d, err %v; want a refusal containing %q", applied, err, want)
	}
	if err := CheckSchema(ctx, connect(t, ctx, db.app)); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("CheckSchema: err %v; want a refusal containing %q", err, want)
	}

	// The history cannot be edited to hide this, even by the owner.
	for _, statement := range []string{
		`UPDATE schema_migrations SET name = 'edited' WHERE version = 10`,
		`DELETE FROM schema_migrations WHERE version = 10`,
	} {
		_, err := conn.Exec(ctx, statement)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" || !strings.Contains(pgErr.Message, "schema_migrations cannot be changed") {
			t.Errorf("%s: err %v; want insufficient_privilege, schema_migrations cannot be changed", statement, err)
		}
	}
}

func TestCheckSchemaRefusesAnUnmigratedDatabase(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	ctx := testContext(t)
	err := CheckSchema(ctx, connect(t, ctx, db.app))
	const want = "the database schema is at version 0 and this build needs 9: run `mile migrate` first"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v; want %q", err, want)
	}
}
