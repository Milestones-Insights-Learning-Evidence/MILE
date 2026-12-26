package database

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	queries "github.com/Milestones-Insights-Learning-Evidence/MILE/internal/db"
)

// ErrStale means the task is no longer at the version the client saw: someone
// else changed it first. The API answers 409 (ADR-07 section 6).
var ErrStale = errors.New("the task has changed since it was read")

// ErrNoBoard means the board does not exist.
var ErrNoBoard = errors.New("the board does not exist")

// InBoardTx runs one change to a task in the order db/SCHEMA.md sets out:
//
//  1. InBoardTx takes a shared lock on the board.
//  2. fn updates the task with the version the client expects, through MustUpdate.
//  3. fn inserts the event rows for what changed.
//  4. InBoardTx commits, and the database runs its deferred checks.
//
// Every task change takes its locks in this order, so a change and a workflow
// version switch wait for each other instead of deadlocking.
//
// As with InTx, fn can run more than once and must do nothing outside q.
func (db *DB) InBoardTx(ctx context.Context, boardID pgtype.UUID, fn func(q *queries.Queries, board queries.LockBoardRow) error) error {
	return db.InTx(ctx, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := queries.New(tx)
		board, err := q.LockBoard(ctx, boardID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoBoard
		}
		if err != nil {
			return fmt.Errorf("lock the board: %w", err)
		}
		return fn(q, board)
	})
}

// MustUpdate turns the result of a versioned UPDATE into an error: ErrStale when
// no row matched. It wraps the query call: MustUpdate(q.MoveTask(ctx, params)).
func MustUpdate(rows int64, err error) error {
	if err == nil && rows == 0 {
		return ErrStale
	}
	return err
}
