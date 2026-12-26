package database

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/prometheus/client_golang/prometheus"
)

// fakeTx records how a transaction ended. Embedding pgx.Tx satisfies the
// interface; any method the code under test should not call panics.
type fakeTx struct {
	pgx.Tx
	b *fakeBeginner
}

func (tx fakeTx) Commit(context.Context) error {
	tx.b.commits++
	if len(tx.b.commitErrs) > 0 {
		err := tx.b.commitErrs[0]
		tx.b.commitErrs = tx.b.commitErrs[1:]
		return err
	}
	return nil
}

func (tx fakeTx) Rollback(ctx context.Context) error {
	if ctx.Err() != nil {
		tx.b.rollbackOnCancelledCtx = true
	}
	tx.b.rollbacks++
	return nil
}

type fakeBeginner struct {
	begins, commits, rollbacks int
	beginErr                   error
	commitErrs                 []error // returned by successive commits
	rollbackOnCancelledCtx     bool
}

func (b *fakeBeginner) BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error) {
	b.begins++
	if b.beginErr != nil {
		return nil, b.beginErr
	}
	return fakeTx{b: b}, nil
}

func pgError(code string) error { return &pgconn.PgError{Code: code, Message: "aborted by the test"} }

func TestInTxRetriesDeadlocksAndSerializationFailures(t *testing.T) {
	b := &fakeBeginner{}
	retries := newRetryCounter()
	results := []error{pgError(codeSerializationFailure), fmt.Errorf("wrapped: %w", pgError(codeDeadlockDetected)), nil}
	calls := 0
	err := inTx(context.Background(), b, pgx.TxOptions{}, retries, func(pgx.Tx) error {
		calls++
		return results[calls-1]
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 3 || b.begins != 3 || b.commits != 1 {
		t.Errorf("fn ran %d times, %d transactions began, %d committed; want 3, 3, 1", calls, b.begins, b.commits)
	}
	if b.rollbacks < 2 {
		t.Errorf("%d rollbacks; the two failed attempts must roll back", b.rollbacks)
	}
	if got := metricValue(t, retries, "serialization_failure"); got != 1 {
		t.Errorf("serialization_failure retries = %v; want 1", got)
	}
	if got := metricValue(t, retries, "deadlock"); got != 1 {
		t.Errorf("deadlock retries = %v; want 1", got)
	}
}

func TestInTxRetriesAFailedCommit(t *testing.T) {
	// A serializable transaction can be aborted at commit.
	b := &fakeBeginner{commitErrs: []error{pgError(codeSerializationFailure)}}
	retries := newRetryCounter()
	calls := 0
	err := inTx(context.Background(), b, pgx.TxOptions{IsoLevel: pgx.Serializable}, retries, func(pgx.Tx) error {
		calls++
		return nil
	})
	if err != nil || calls != 2 || b.commits != 2 {
		t.Fatalf("err = %v, fn ran %d times, %d commits; want nil, 2, 2", err, calls, b.commits)
	}
	if got := metricValue(t, retries, "serialization_failure"); got != 1 {
		t.Errorf("serialization_failure retries = %v; want 1", got)
	}
}

func TestInTxReturnsOtherErrorsAtOnce(t *testing.T) {
	for _, cause := range []error{errors.New("boom"), pgError("23505")} { // 23505: unique_violation
		t.Run(cause.Error(), func(t *testing.T) {
			b := &fakeBeginner{}
			retries := newRetryCounter()
			calls := 0
			err := inTx(context.Background(), b, pgx.TxOptions{}, retries, func(pgx.Tx) error {
				calls++
				return cause
			})
			if !errors.Is(err, cause) {
				t.Fatalf("err = %v; want %v unchanged", err, cause)
			}
			if calls != 1 || b.commits != 0 || b.rollbacks != 1 {
				t.Errorf("fn ran %d times, %d commits, %d rollbacks; want 1, 0, 1", calls, b.commits, b.rollbacks)
			}
			if got := len(gather(t, retries)); got != 0 {
				t.Errorf("%d retry series recorded; want none", got)
			}
		})
	}
}

func TestInTxReturnsABeginError(t *testing.T) {
	cause := errors.New("pool closed")
	b := &fakeBeginner{beginErr: cause}
	err := inTx(context.Background(), b, pgx.TxOptions{}, newRetryCounter(), func(pgx.Tx) error {
		t.Fatal("fn ran without a transaction")
		return nil
	})
	if !errors.Is(err, cause) || b.begins != 1 {
		t.Fatalf("err = %v after %d begins; want %v after 1", err, b.begins, cause)
	}
}

func TestInTxGivesUpAfterFiveAttempts(t *testing.T) {
	b := &fakeBeginner{}
	retries := newRetryCounter()
	calls := 0
	err := inTx(context.Background(), b, pgx.TxOptions{}, retries, func(pgx.Tx) error {
		calls++
		return pgError(codeDeadlockDetected)
	})
	if err == nil || !strings.Contains(err.Error(), "aborted 5 times") || !strings.Contains(err.Error(), "deadlock") {
		t.Fatalf("err = %v; want one saying the transaction was aborted 5 times by a deadlock", err)
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != codeDeadlockDetected {
		t.Errorf("the PostgreSQL error is not wrapped: %v", err)
	}
	if calls != maxAttempts || b.commits != 0 || b.rollbacks != maxAttempts {
		t.Errorf("fn ran %d times, %d commits, %d rollbacks; want %d, 0, %d", calls, b.commits, b.rollbacks, maxAttempts, maxAttempts)
	}
	// The last failure is returned, not retried.
	if got := metricValue(t, retries, "deadlock"); got != maxAttempts-1 {
		t.Errorf("deadlock retries = %v; want %d", got, maxAttempts-1)
	}
}

func TestInTxStopsWaitingWhenTheContextEnds(t *testing.T) {
	b := &fakeBeginner{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	err := inTx(ctx, b, pgx.TxOptions{}, newRetryCounter(), func(pgx.Tx) error {
		calls++
		cancel() // the request gives up while the transaction is being aborted
		return pgError(codeSerializationFailure)
	})
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("err = %v after %d calls; want context.Canceled after 1", err, calls)
	}
	if b.rollbacks != 1 || b.rollbackOnCancelledCtx {
		t.Errorf("rollbacks = %d, with a cancelled context: %v; want 1 rollback that ignores the cancellation", b.rollbacks, b.rollbackOnCancelledCtx)
	}
}

func TestInTxCommitsOnSuccessAndRollsBackOnError(t *testing.T) {
	b := &fakeBeginner{}
	if err := inTx(context.Background(), b, pgx.TxOptions{}, newRetryCounter(), func(pgx.Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}
	// Rollback after a successful commit is a no-op on a real pgx.Tx, so it may happen.
	if b.commits != 1 {
		t.Errorf("success: %d commits; want 1", b.commits)
	}

	b = &fakeBeginner{}
	cause := errors.New("validation failed")
	if err := inTx(context.Background(), b, pgx.TxOptions{}, newRetryCounter(), func(pgx.Tx) error { return cause }); !errors.Is(err, cause) {
		t.Fatalf("err = %v; want %v", err, cause)
	}
	if b.commits != 0 || b.rollbacks != 1 {
		t.Errorf("error: %d commits, %d rollbacks; want 0, 1", b.commits, b.rollbacks)
	}
}

func TestInTxRollsBackWhenFnPanics(t *testing.T) {
	b := &fakeBeginner{}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the panic did not reach the caller")
			}
		}()
		_ = inTx(context.Background(), b, pgx.TxOptions{}, newRetryCounter(), func(pgx.Tx) error { panic("bug in fn") })
	}()
	if b.commits != 0 || b.rollbacks != 1 {
		t.Errorf("%d commits, %d rollbacks; want 0, 1, so the connection goes back to the pool", b.commits, b.rollbacks)
	}
}

func TestRetryReason(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{nil, ""},
		{errors.New("plain"), ""},
		{context.DeadlineExceeded, ""},
		{pgError("23505"), ""},
		{pgError(codeSerializationFailure), "serialization_failure"},
		{fmt.Errorf("in a transaction: %w", pgError(codeDeadlockDetected)), "deadlock"},
	} {
		if got := retryReason(tc.err); got != tc.want {
			t.Errorf("retryReason(%v) = %q; want %q", tc.err, got, tc.want)
		}
	}
}

func TestBackoffStaysWithinItsBounds(t *testing.T) {
	for attempt := 1; attempt < maxAttempts; attempt++ {
		ceiling := 10 * time.Millisecond << (attempt - 1)
		for range 1000 {
			if d := backoff(attempt); d < ceiling/2 || d >= ceiling {
				t.Fatalf("backoff(%d) = %v; want within [%v, %v)", attempt, d, ceiling/2, ceiling)
			}
		}
	}
	if ceiling := backoff(maxAttempts - 1); ceiling >= 80*time.Millisecond {
		t.Errorf("the longest wait is %v; want under 80ms", ceiling)
	}
}

// gather returns the value of each series a collector exports, keyed by its
// label values joined with "/". It reads the metrics through a registry, as a
// scrape does.
func gather(t *testing.T, c prometheus.Collector) map[string]float64 {
	t.Helper()
	registry := prometheus.NewPedanticRegistry()
	registry.MustRegister(c)
	families, err := registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]float64{}
	for _, f := range families {
		for _, m := range f.GetMetric() {
			var labels []string
			for _, l := range m.GetLabel() {
				labels = append(labels, l.GetValue())
			}
			values[strings.Join(labels, "/")] = m.GetGauge().GetValue() + m.GetCounter().GetValue()
		}
	}
	return values
}

// metricValue is the value of the series with the given label values, or 0.
func metricValue(t *testing.T, c prometheus.Collector, labels string) float64 {
	t.Helper()
	return gather(t, c)[labels]
}
