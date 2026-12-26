package database

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/prometheus/client_golang/prometheus"
)

// SQLSTATE codes PostgreSQL uses when it aborts a transaction that would be
// correct if simply run again (db/SCHEMA.md, "How the application writes a change").
const (
	codeSerializationFailure = "40001"
	codeDeadlockDetected     = "40P01"
)

// maxAttempts bounds the retries, so a hot spot turns into an error the caller
// sees instead of a request that never ends.
const maxAttempts = 5

// beginner starts transactions; *pgxpool.Pool satisfies it. Tests substitute it.
type beginner interface {
	BeginTx(ctx context.Context, options pgx.TxOptions) (pgx.Tx, error)
}

// InTx runs fn in a transaction and commits it. If PostgreSQL aborts the
// transaction with a deadlock or a serialization failure, InTx rolls back,
// waits briefly and runs fn again, up to five attempts in all.
//
// Because fn can run more than once, it must do nothing outside tx that cannot
// be repeated: no HTTP call, no message sent, no counter incremented. Work that
// must follow a commit goes in the outbox table, in the same transaction.
func (db *DB) InTx(ctx context.Context, options pgx.TxOptions, fn func(pgx.Tx) error) error {
	return inTx(ctx, db.pool, options, db.retries, fn)
}

func inTx(ctx context.Context, b beginner, options pgx.TxOptions, retries *prometheus.CounterVec, fn func(pgx.Tx) error) error {
	for attempt := 1; ; attempt++ {
		err := runOnce(ctx, b, options, fn)
		reason := retryReason(err)
		if reason == "" {
			return err
		}
		if attempt == maxAttempts {
			return fmt.Errorf("transaction aborted %d times by PostgreSQL (%s): %w", attempt, reason, err)
		}
		retries.WithLabelValues(reason).Inc()
		if err := sleep(ctx, backoff(attempt)); err != nil {
			return err
		}
	}
}

// runOnce runs one attempt. The schema's deferred checks run at commit, so a
// constraint failure surfaces from Commit too.
func runOnce(ctx context.Context, b beginner, options pgx.TxOptions, fn func(pgx.Tx) error) error {
	tx, err := b.BeginTx(ctx, options)
	if err != nil {
		return err
	}
	// Runs on every path, a panic in fn included, so the connection always goes
	// back to the pool. After a successful commit it does nothing.
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// retryReason names the error when running the transaction again may succeed,
// and returns "" otherwise.
func retryReason(err error) string {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return ""
	}
	switch pgErr.Code {
	case codeSerializationFailure:
		return "serialization_failure"
	case codeDeadlockDetected:
		return "deadlock"
	}
	return ""
}

// backoff waits longer after each failure, with jitter so that two
// transactions that collided do not collide again: up to 10, 20, 40, 80 ms.
func backoff(attempt int) time.Duration {
	ceiling := 10 * time.Millisecond << (attempt - 1)
	return ceiling/2 + rand.N(ceiling/2)
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func newRetryCounter() *prometheus.CounterVec {
	return prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "mile_db_transaction_retries_total",
		Help: "Transactions run again after PostgreSQL aborted them, by reason (deadlock or serialization_failure).",
	}, []string{"reason"})
}
