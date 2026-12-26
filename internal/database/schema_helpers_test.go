package database

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// testRole is one of the four login roles.
type testRole string

const (
	app       testRole = "application"
	retention testRole = "retention"
	backup    testRole = "backup"
	owner     testRole = "owner"
)

// schemaTest runs the steps of TestSchema.
type schemaTest struct {
	t       *testing.T // the current section
	ctx     context.Context
	db      testDB
	conns   map[testRole]*pgx.Conn
	stopped bool // a step the later ones build on has failed
}

func newSchemaTest(t *testing.T) *schemaTest {
	t.Helper()
	db := migratedTestDB(t)
	ctx := testContext(t)
	return &schemaTest{t: t, ctx: ctx, db: db, conns: map[testRole]*pgx.Conn{
		app:       connect(t, ctx, db.app),
		retention: connect(t, ctx, db.retention),
		backup:    connect(t, ctx, db.backup),
		owner:     connect(t, ctx, db.migrator),
	}}
}

func (s *schemaTest) section(title string, steps func()) {
	outer := s.t
	defer func() { s.t = outer }()
	outer.Run(title, func(t *testing.T) {
		s.t = t
		steps()
	})
}

func (s *schemaTest) step(name string, run func(t *testing.T)) {
	s.t.Run(name, func(t *testing.T) {
		if s.stopped {
			t.Skip("an earlier step failed")
		}
		run(t)
	})
}

// ok runs SQL that must succeed.
func (s *schemaTest) ok(name string, as testRole, sql string) {
	s.step(name, func(t *testing.T) {
		if _, err := runSQL(s.ctx, s.conns[as], sql); err != nil {
			s.stopped = true
			t.Fatalf("as the %s role: %s", as, errorText(err))
		}
	})
}

// refused runs SQL that PostgreSQL must refuse with an error containing want.
func (s *schemaTest) refused(name string, as testRole, want, sql string) {
	s.step(name, func(t *testing.T) {
		out, err := runSQL(s.ctx, s.conns[as], sql)
		checkRefused(t, err, want)
		if err == nil {
			t.Logf("it returned %q", out)
			s.stopped = true // the change went in, so later steps would mislead
		}
	})
}

// returns runs SQL whose last statement must return want, written as psql -tA does.
func (s *schemaTest) returns(name string, as testRole, want, sql string) {
	s.step(name, func(t *testing.T) {
		got, err := runSQL(s.ctx, s.conns[as], sql)
		if err != nil {
			t.Fatalf("as the %s role: %s", as, errorText(err))
		}
		if got != want {
			t.Errorf("got %q; want %q", got, want)
		}
	})
}

// race runs first as the application role and leaves its transaction open, runs
// second in another session, and commits first once PostgreSQL reports that
// second waits for it. second must then be refused with an error containing want.
func (s *schemaTest) race(name, want, first, second string) {
	s.step(name, func(t *testing.T) {
		a, b := connect(t, s.ctx, s.db.app), connect(t, s.ctx, s.db.app)
		if _, err := a.Exec(s.ctx, expand(first)); err != nil {
			t.Fatalf("first session: %s", errorText(err))
		}
		done := make(chan error, 1)
		go func() { _, err := runSQL(s.ctx, b, second); done <- err }()
		waitUntilBlocked(t, s.ctx, s.conns[owner], b.PgConn().PID(), a.PgConn().PID())
		if _, err := a.Exec(s.ctx, "COMMIT"); err != nil {
			t.Fatalf("first session: %s", errorText(err))
		}
		checkRefused(t, <-done, want)
	})
}

// waitUntilBlocked returns once session waiting is blocked by session holding.
func waitUntilBlocked(t *testing.T, ctx context.Context, observer *pgx.Conn, waiting, holding uint32) {
	t.Helper()
	waitFor(t, ctx, observer, "SELECT $1::int = ANY (pg_blocking_pids($2::int))", int32(holding), int32(waiting))
}

// waitFor runs a query until it returns true, or fails after 10 seconds.
func waitFor(t *testing.T, ctx context.Context, conn *pgx.Conn, query string, args ...any) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var done bool
		if err := conn.QueryRow(ctx, query, args...).Scan(&done); err != nil {
			t.Fatal(err)
		}
		if done {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no session waited for a lock within 10 seconds")
}

// backupAndRestore dumps the database with pg_dump as each role and restores it
// into an empty one, with the PostgreSQL programs an operator would use.
func (s *schemaTest) backupAndRestore() {
	var dump []byte
	s.step("the application role cannot take a backup", func(t *testing.T) {
		if _, stderr, err := pgTool(t, s.ctx, nil, "pg_dump", s.db.app, "-Fc"); err == nil || !strings.Contains(stderr, "permission denied") {
			t.Errorf("pg_dump as the application role: err %v, output %s; want permission denied", err, stderr)
		}
	})
	s.step("the backup role can dump the whole database", func(t *testing.T) {
		out, stderr, err := pgTool(t, s.ctx, nil, "pg_dump", s.db.backup, "-Fc")
		if err != nil {
			s.stopped = true
			t.Fatalf("pg_dump: %v: %s", err, stderr)
		}
		dump = out
	})
	// Connected through the section's test, so that they outlive the first step.
	var restored testDB
	var conn *pgx.Conn
	if !s.stopped && dump != nil {
		restored = newTestDB(s.t)
	}
	s.step("the dump restores into an empty database without error", func(t *testing.T) {
		if dump == nil {
			t.Skip("there is no dump")
		}
		if _, stderr, err := pgTool(t, s.ctx, dump, "pg_restore", restored.migrator, "--no-owner", "--exit-on-error"); err != nil {
			t.Fatalf("pg_restore: %v: %s", err, stderr)
		}
		conn = connect(s.t, s.ctx, restored.migrator)
	})
	check := func(name string, run func(t *testing.T)) {
		s.step(name, func(t *testing.T) {
			if conn == nil {
				t.Skip("the database was not restored")
			}
			run(t)
		})
	}
	check("the restored database holds the same history", func(t *testing.T) {
		const counts = `SELECT (SELECT count(*) FROM transitions), (SELECT count(*) FROM reason_records),
			(SELECT count(*) FROM task_tag_events), (SELECT count(*) FROM settings_changes), (SELECT max(seq) FROM transitions)`
		want, err := runSQL(s.ctx, s.conns[owner], counts)
		if err != nil {
			t.Fatal(errorText(err))
		}
		got, err := runSQL(s.ctx, conn, counts)
		if err != nil || got != want {
			t.Errorf("restored counts %q, err %v; want %q", got, err, want)
		}
	})
	check("the restored database is still append-only", func(t *testing.T) {
		_, err := runSQL(s.ctx, conn, "UPDATE transitions SET is_backward = false")
		checkRefused(t, err, "append-only")
	})
	check("the restored database still refuses TRUNCATE on every table", func(t *testing.T) {
		got, err := runSQL(s.ctx, conn, `SELECT count(*) FROM pg_tables t WHERE schemaname = 'public'
			AND NOT EXISTS (SELECT 1 FROM pg_trigger g WHERE g.tgrelid = format('%I', t.tablename)::regclass AND g.tgname = 'no_truncate')`)
		if err != nil || got != "0" {
			t.Errorf("tables without the no_truncate trigger: %q, err %v; want 0", got, err)
		}
	})
}

// pgTool runs pg_dump or pg_restore against the database in rawURL. The tool
// must be at least as new as the server, so MILE_TEST_PG_EXEC can name a command
// that runs it beside the server ("docker exec -i CONTAINER"), where it connects
// over the local socket. Without it the tool comes from PATH.
func pgTool(t *testing.T, ctx context.Context, stdin []byte, tool, rawURL string, args ...string) (stdout []byte, stderr string, err error) {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal("a database URL could not be parsed")
	}
	command := append(strings.Fields(os.Getenv("MILE_TEST_PG_EXEC")), tool,
		"-U", u.User.Username(), "-d", strings.TrimPrefix(u.Path, "/"))
	command = append(command, args...)
	program, err := exec.LookPath(command[0])
	if err != nil {
		const how = "is not installed; set MILE_TEST_PG_EXEC to run the PostgreSQL programs in the database container, as `make test-db` does"
		if os.Getenv("MILE_TEST_REQUIRE_DATABASE") == "1" {
			t.Fatal(command[0], how)
		}
		t.Skip(command[0], how)
	}
	cmd := exec.CommandContext(ctx, program, command[1:]...)
	password, _ := u.User.Password()
	cmd.Env = append(os.Environ(), "PGHOST="+u.Hostname(), "PGPORT="+u.Port(), "PGPASSWORD="+password)
	var out, errOut bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(stdin), &out, &errOut
	err = cmd.Run()
	return out.Bytes(), errOut.String(), err
}

// runSQL runs one or more statements with the simple protocol, as psql does, and
// returns the last result: columns joined by "|", rows by a newline. A failure
// leaves no transaction open.
func runSQL(ctx context.Context, conn *pgx.Conn, sql string) (string, error) {
	results, err := conn.PgConn().Exec(ctx, expand(sql)).ReadAll()
	if err != nil {
		_, _ = conn.Exec(ctx, "ROLLBACK")
		return "", err
	}
	if len(results) == 0 {
		return "", nil
	}
	var rows []string
	for _, row := range results[len(results)-1].Rows {
		rows = append(rows, string(bytes.Join(row, []byte("|"))))
	}
	return strings.Join(rows, "\n"), nil
}

var testIDPattern = regexp.MustCompile(`:'(\w+)'`)

// expand replaces the names described in schema_test.go.
func expand(sql string) string {
	sql = testIDPattern.ReplaceAllStringFunc(sql, func(match string) string {
		id, ok := testIDs[match[2:len(match)-1]]
		if !ok {
			panic("schema test: unknown identifier " + match)
		}
		return "'" + id + "'"
	})
	return strings.NewReplacer(
		":GENERAL", "(SELECT id FROM skill_tags WHERE department_id = '"+testIDs["DEP"]+"' AND name = 'General')",
		":CURSET", "(SELECT id FROM reason_code_set_current)",
	).Replace(sql)
}

func checkRefused(t *testing.T, err error, want string) {
	t.Helper()
	var pgErr *pgconn.PgError
	switch {
	case err == nil:
		t.Errorf("it was accepted; want an error containing %q", want)
	case !errors.As(err, &pgErr):
		t.Errorf("it failed outside PostgreSQL: %v; want an error containing %q", err, want)
	case !strings.Contains(strings.ToLower(errorText(err)), strings.ToLower(want)):
		t.Errorf("refused with %q; want an error containing %q", errorText(err), want)
	}
}

// errorText includes the detail psql prints and PgError.Error leaves out.
func errorText(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return strings.TrimSpace(pgErr.Message + " " + pgErr.Detail + " " + pgErr.Where)
	}
	return err.Error()
}
