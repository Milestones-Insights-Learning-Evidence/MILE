package database

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	queries "github.com/Milestones-Insights-Learning-Evidence/MILE/internal/db"
)

// openBoard returns a pool of the application role on a new database that holds
// one board with task T1, at version 1 in the To do column.
func openBoard(t *testing.T) (context.Context, testDB, *DB) {
	t.Helper()
	tdb := migratedTestDB(t)
	ctx := testContext(t)
	conn := connect(t, ctx, tdb.app)
	for _, sql := range []string{seedSQL, seedTaskSQL} {
		if _, err := runSQL(ctx, conn, sql); err != nil {
			t.Fatal(errorText(err))
		}
	}
	db, err := Open(ctx, tdb.app, PoolOptions{MaxConns: 4})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return ctx, tdb, db
}

func testID(t *testing.T, name string) (id pgtype.UUID) {
	t.Helper()
	if err := id.Scan(testIDs[name]); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return id
}

// pause lets a test act at one point inside a move.
type pause struct{ afterLock, afterUpdate func() }

// moveT1 is a card move as the application will write it.
func moveT1(t *testing.T, ctx context.Context, db *DB, column string, version int64, p pause) error {
	t.Helper()
	return db.InBoardTx(ctx, testID(t, "BOARD"), func(q *queries.Queries, board queries.LockBoardRow) error {
		if p.afterLock != nil {
			p.afterLock()
		}
		if err := MustUpdate(q.MoveTask(ctx, queries.MoveTaskParams{
			TaskID: testID(t, "T1"), BoardID: board.ID, ToColumnID: testID(t, column), ExpectedVersion: version,
		})); err != nil {
			return err
		}
		if p.afterUpdate != nil {
			p.afterUpdate()
		}
		_, err := q.RecordMove(ctx, queries.RecordMoveParams{
			TaskID: testID(t, "T1"), WorkflowVersionID: board.WorkflowVersionID, ToColumnID: testID(t, column), ActorUserID: testID(t, "UINTERN"),
		})
		return err
	})
}

func TestInBoardTxWritesAMoveAndRefusesAStaleOne(t *testing.T) {
	t.Parallel()
	ctx, _, db := openBoard(t)

	if err := moveT1(t, ctx, db, "DOING", 1, pause{}); err != nil {
		t.Fatalf("move at the current version: %v", err)
	}
	if err := moveT1(t, ctx, db, "REVIEW", 1, pause{}); !errors.Is(err, ErrStale) {
		t.Fatalf("move at an old version: err = %v; want ErrStale", err)
	}
	// Backward without a reason: the deferred check refuses it at commit (428).
	err := moveT1(t, ctx, db, "TODO", 2, pause{})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || !strings.Contains(pgErr.Message, "needs a reason") {
		t.Fatalf("backward move with no reason: err = %v", err)
	}

	var version, moves int
	var column pgtype.UUID
	if err := db.Pool().QueryRow(ctx, `SELECT version, column_id, (SELECT count(*) FROM transitions WHERE task_id = tasks.id AND kind = 'move')
		FROM tasks WHERE id = $1`, testID(t, "T1")).Scan(&version, &column, &moves); err != nil {
		t.Fatal(err)
	}
	if version != 2 || moves != 1 || column != testID(t, "DOING") {
		t.Errorf("version %d, %d moves, column %s; want only the first move", version, moves, column)
	}
}

func TestInBoardTxOnAMissingBoard(t *testing.T) {
	t.Parallel()
	ctx, _, db := openBoard(t)
	err := db.InBoardTx(ctx, testID(t, "ORG"), func(*queries.Queries, queries.LockBoardRow) error {
		t.Error("the change ran without a board")
		return nil
	})
	if !errors.Is(err, ErrNoBoard) {
		t.Fatalf("err = %v; want ErrNoBoard", err)
	}
}

// Two people move the same card from the version both of them see. The second
// waits for the first, then learns that its version is old.
func TestTwoMovesFromTheSameVersion(t *testing.T) {
	t.Parallel()
	ctx, tdb, db := openBoard(t)
	observer := connect(t, ctx, tdb.admin)
	second := make(chan error, 1)
	err := moveT1(t, ctx, db, "DOING", 1, pause{afterUpdate: func() {
		go func() { second <- moveT1(t, ctx, db, "REVIEW", 1, pause{}) }()
		waitForAnyLock(t, ctx, observer)
	}})
	if err != nil {
		t.Fatalf("first move: %v", err)
	}
	if err := <-second; !errors.Is(err, ErrStale) {
		t.Fatalf("second move: err = %v; want ErrStale", err)
	}
	if n := metricValue(t, db.retries, "deadlock") + metricValue(t, db.retries, "serialization_failure"); n != 0 {
		t.Errorf("%v retries; want none", n)
	}
}

// A move that has only reached step 1 already holds off a workflow version
// switch, which locks the board and then its tasks. Without step 1 the move would
// lock its task first, and the two could deadlock.
func TestABoardSwitchWaitsForAMoveInsteadOfDeadlocking(t *testing.T) {
	t.Parallel()
	ctx, tdb, db := openBoard(t)
	observer := connect(t, ctx, tdb.admin)
	switched := make(chan error, 1)
	err := moveT1(t, ctx, db, "DOING", 1, pause{afterLock: func() {
		go func() {
			switched <- pgx.BeginFunc(ctx, db.Pool(), func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, "SELECT 1 FROM boards WHERE id = $1 FOR UPDATE", testID(t, "BOARD")); err != nil {
					return err
				}
				_, err := tx.Exec(ctx, "SELECT 1 FROM tasks WHERE board_id = $1 FOR UPDATE", testID(t, "BOARD"))
				return err
			})
		}()
		waitForAnyLock(t, ctx, observer)
	}})
	if err != nil {
		t.Fatalf("move: %v", err)
	}
	if err := <-switched; err != nil {
		t.Fatalf("switch: %v", err)
	}
	if n := metricValue(t, db.retries, "deadlock"); n != 0 {
		t.Errorf("%v deadlock retries; want none", n)
	}
}

func TestServerLimits(t *testing.T) {
	t.Parallel()
	tdb := newTestDB(t)
	ctx := testContext(t)
	show := func(q queryer) (got [3]string) {
		if err := q.QueryRow(ctx, `SELECT current_setting('statement_timeout'), current_setting('lock_timeout'),
			current_setting('idle_in_transaction_session_timeout')`).Scan(&got[0], &got[1], &got[2]); err != nil {
			t.Fatal(err)
		}
		return got
	}
	open := func(url string) *DB {
		db, err := Open(ctx, url, PoolOptions{MaxConns: 2})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(db.Close)
		return db
	}
	if got, want := show(open(tdb.app).Pool()), [3]string{"30s", "5s", "1min"}; got != want {
		t.Errorf("limits of serve = %v; want %v", got, want)
	}
	limited := open(tdb.app + "&statement_timeout=100ms")
	if got, want := show(limited.Pool()), [3]string{"100ms", "5s", "1min"}; got != want {
		t.Errorf("limits with statement_timeout in the URL = %v; want %v", got, want)
	}
	_, err := limited.Pool().Exec(ctx, "SELECT pg_sleep(30)")
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "57014" {
		t.Errorf("a query over the limit: err = %v; want it cancelled (57014)", err)
	}
	if got, want := show(connect(t, ctx, tdb.migrator)), [3]string{"0", "0", "0"}; got != want {
		t.Errorf("limits of migrate = %v; want none", got)
	}
}

// waitForAnyLock returns once some session on this database waits for a lock.
func waitForAnyLock(t *testing.T, ctx context.Context, observer *pgx.Conn) {
	t.Helper()
	waitFor(t, ctx, observer, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
		WHERE datname = current_database() AND cardinality(pg_blocking_pids(pid)) > 0)`)
}
