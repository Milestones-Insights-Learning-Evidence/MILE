package database

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"regexp"
	"strconv"
	"time"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/internal/database/migrations"
	"github.com/jackc/pgx/v5"
)

// Migration is one embedded schema migration.
type Migration struct {
	Version  int
	Name     string
	SQL      string
	Checksum [sha256.Size]byte
}

// migrateLockKey is the PostgreSQL advisory lock `mile migrate` holds while it
// runs, so two runs started at once apply each migration only once. The value
// is the ASCII text "MILEmigr"; it only has to differ from MILE's other locks.
const migrateLockKey int64 = 0x4d494c456d696772

var migrationFile = regexp.MustCompile(`^(\d{4})_([a-z0-9_]{1,64})\.up\.sql$`)

// Migrations returns the embedded migrations in version order.
func Migrations() ([]Migration, error) { return readMigrations(migrations.FS) }

// readMigrations reads NNNN_name.up.sql files. Versions must run 1, 2, 3 and
// so on without a gap, so a missing or misnamed file fails every build's tests
// rather than one customer's upgrade.
func readMigrations(files fs.FS) ([]Migration, error) {
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, fmt.Errorf("read the embedded migrations: %w", err)
	}
	var list []Migration
	for _, entry := range entries { // ReadDir sorts by name, which is version order
		match := migrationFile.FindStringSubmatch(entry.Name())
		if match == nil {
			return nil, fmt.Errorf("embedded migration %q is not named NNNN_name.up.sql", entry.Name())
		}
		version, _ := strconv.Atoi(match[1])
		if version != len(list)+1 {
			return nil, fmt.Errorf("embedded migration %q: versions must run 1, 2, 3 and so on without a gap", entry.Name())
		}
		data, err := fs.ReadFile(files, entry.Name())
		if err != nil {
			return nil, fmt.Errorf("read embedded migration %q: %w", entry.Name(), err)
		}
		list = append(list, Migration{Version: version, Name: match[2], SQL: string(data), Checksum: sha256.Sum256(data)})
	}
	if len(list) == 0 {
		return nil, errors.New("no migrations are embedded")
	}
	return list, nil
}

type appliedMigration struct {
	version  int
	name     string
	checksum []byte
}

// queryer is what reading the schema state needs: a connection, a pool or a
// transaction.
type queryer interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// readApplied returns the rows of schema_migrations in version order, or none
// when the table does not exist yet (a new, empty database).
func readApplied(ctx context.Context, db queryer) ([]appliedMigration, error) {
	var exists bool
	if err := db.QueryRow(ctx, `SELECT to_regclass('public.schema_migrations') IS NOT NULL`).Scan(&exists); err != nil {
		return nil, fmt.Errorf("read the migration history: %w", err)
	}
	if !exists {
		return nil, nil
	}
	rows, err := db.Query(ctx, `SELECT version, name, checksum FROM schema_migrations ORDER BY version`)
	if err != nil {
		return nil, fmt.Errorf("read the migration history: %w", err)
	}
	applied, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (appliedMigration, error) {
		var a appliedMigration
		err := row.Scan(&a.version, &a.name, &a.checksum)
		return a, err
	})
	if err != nil {
		return nil, fmt.Errorf("read the migration history: %w", err)
	}
	return applied, nil
}

// compareHistory checks that the database's history is a prefix of the
// embedded list: same versions, same names, same file contents. Anything else
// means the binary and the database disagree about what the schema is.
func compareHistory(embedded []Migration, applied []appliedMigration) error {
	for i, a := range applied {
		if a.version != i+1 {
			return fmt.Errorf("the migration history is not continuous at version %d; it must hold versions 1 to %d", a.version, len(applied))
		}
		if a.version > len(embedded) {
			return fmt.Errorf("the database has migration %04d_%s, which this build of MILE does not know (it knows up to %04d): run the MILE version that applied it, or a newer one", a.version, a.name, len(embedded))
		}
		m := embedded[i]
		if a.name != m.Name || !bytes.Equal(a.checksum, m.Checksum[:]) {
			return fmt.Errorf("migration %04d_%s was changed after it was applied; restore the original file, because a schema change needs a new migration", m.Version, m.Name)
		}
	}
	return nil
}

// CheckSchema reports whether the database holds exactly the schema this build
// expects. serve calls it before taking traffic.
func CheckSchema(ctx context.Context, db queryer) error {
	embedded, err := Migrations()
	if err != nil {
		return err
	}
	applied, err := readApplied(ctx, db)
	if err != nil {
		return err
	}
	if err := compareHistory(embedded, applied); err != nil {
		return err
	}
	if len(applied) < len(embedded) {
		return fmt.Errorf("the database schema is at version %d and this build needs %d: run `mile migrate` first", len(applied), len(embedded))
	}
	return nil
}

// Migrate applies every pending migration over conn, which must be connected
// as the owner of the database (mile_migrator). Each migration runs in its own
// transaction together with its row in schema_migrations, so a failure leaves
// the database at the previous version. It returns the schema version reached
// and how many migrations it applied.
func Migrate(ctx context.Context, conn *pgx.Conn, logger *slog.Logger) (version, appliedNow int, err error) {
	embedded, err := Migrations()
	if err != nil {
		return 0, 0, err
	}
	return migrate(ctx, conn, logger, embedded)
}

// migrate is Migrate with the list of migrations as an argument, so that a
// test can give it one that fails.
func migrate(ctx context.Context, conn *pgx.Conn, logger *slog.Logger, embedded []Migration) (version, appliedNow int, err error) {
	if err := checkMigratorRole(ctx, conn); err != nil {
		return 0, 0, err
	}

	// A session-level lock: PostgreSQL releases it if this process dies, so a
	// crash never leaves the database locked.
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, migrateLockKey).Scan(&locked); err != nil {
		return 0, 0, fmt.Errorf("take the migration lock: %w", err)
	}
	if !locked {
		logger.Info("another migration is running; waiting for it to finish")
		if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, migrateLockKey); err != nil {
			return 0, 0, fmt.Errorf("wait for the migration lock: %w", err)
		}
	}
	defer func() {
		// Unlock even if ctx was cancelled; the connection closes soon after anyway.
		unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, _ = conn.Exec(unlockCtx, `SELECT pg_advisory_unlock($1)`, migrateLockKey)
	}()

	// Read the history only after taking the lock: a run that waited sees what
	// the other run applied.
	applied, err := readApplied(ctx, conn)
	if err != nil {
		return 0, 0, err
	}
	if err := compareHistory(embedded, applied); err != nil {
		return len(applied), 0, err
	}
	version = len(applied)
	for _, m := range embedded[len(applied):] {
		started := time.Now()
		err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			// No arguments, so pgx sends the file with the simple protocol, which
			// runs every statement in it.
			if _, err := tx.Exec(ctx, m.SQL); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version, name, checksum) VALUES ($1, $2, $3)`,
				m.Version, m.Name, m.Checksum[:])
			return err
		})
		if err != nil {
			return version, appliedNow, fmt.Errorf("migration %04d_%s failed and was rolled back: %w", m.Version, m.Name, err)
		}
		version, appliedNow = m.Version, appliedNow+1
		logger.Info("migration applied", "version", m.Version, "name", m.Name, "duration_ms", time.Since(started).Milliseconds())
	}
	return version, appliedNow, nil
}

// checkMigratorRole refuses a superuser, and any role that is not the owner of
// the database. Objects a migration creates belong to the role that runs it,
// and the grants in migration 0007 assume that role is the database owner.
func checkMigratorRole(ctx context.Context, conn *pgx.Conn) error {
	var user, owner string
	var superuser bool
	err := conn.QueryRow(ctx, `
		SELECT current_user,
		       pg_get_userbyid(d.datdba),
		       (SELECT rolsuper FROM pg_roles WHERE rolname = session_user)
		    OR (SELECT rolsuper FROM pg_roles WHERE rolname = current_user)
		FROM pg_database d WHERE d.datname = current_database()`).Scan(&user, &owner, &superuser)
	if err != nil {
		return fmt.Errorf("check the database role: %w", err)
	}
	if superuser {
		return fmt.Errorf("MILE_DATABASE_MIGRATOR_URL connects as %q, a superuser; connect as the owner of the database (%s, created by db/roles.sql) so that it owns the schema", user, owner)
	}
	if user != owner {
		return fmt.Errorf("MILE_DATABASE_MIGRATOR_URL connects as %q, but the database is owned by %q; migrations must run as the owner", user, owner)
	}
	return nil
}
