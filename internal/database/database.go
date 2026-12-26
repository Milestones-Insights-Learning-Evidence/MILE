// Package database connects MILE to PostgreSQL: the connection pool of the
// application role, the checks serve makes before it takes traffic, schema
// migrations, and transactions that retry on deadlock and serialization
// failure. db/SCHEMA.md describes the schema and the four roles (plan 4.6).
package database

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// PoolOptions configures the application role's connection pool.
type PoolOptions struct {
	// MaxConns caps open connections. Its default is provisional; Phase 8
	// sizes it from the capacity test.
	MaxConns int32
}

// serverLimits bound what one connection of the server can hold up, so a stuck
// query or a forgotten transaction cannot take the whole pool with it
// (docs/threat-model.md, TM-2). PostgreSQL enforces them. They are starting
// values, reviewed with the pool size in Phase 8.
//
// An administrator can set another value in MILE_DATABASE_URL, for example
// ?statement_timeout=60s. `mile migrate` does not use them: a migration may
// rightly take longer.
var serverLimits = map[string]string{
	"statement_timeout":                   "30s",
	"lock_timeout":                        "5s",
	"idle_in_transaction_session_timeout": "60s",
}

// setDefaults adds the parameters the URL does not already set.
func setDefaults(params, defaults map[string]string) {
	for name, value := range defaults {
		if params[name] == "" {
			params[name] = value
		}
	}
}

// DB is the application role's connection pool.
type DB struct {
	pool    *pgxpool.Pool
	retries *prometheus.CounterVec
}

// Open creates the pool and makes one connection to prove the URL, the
// password and the network work. It does not check the role; call
// CheckRuntimeRole and CheckSchema before serving.
func Open(ctx context.Context, url string, options PoolOptions) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, urlError(url)
	}
	cfg.MaxConns = options.MaxConns
	cfg.MaxConnLifetime = time.Hour             // pick up failovers and rotated passwords
	cfg.MaxConnLifetimeJitter = 5 * time.Minute // without replacing every connection at once
	cfg.MaxConnIdleTime = 30 * time.Minute
	setDefaults(cfg.ConnConfig.RuntimeParams, map[string]string{"application_name": "mile"})
	setDefaults(cfg.ConnConfig.RuntimeParams, serverLimits)
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create the database pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to the database: %w", err)
	}
	return &DB{pool: pool, retries: newRetryCounter()}, nil
}

// Close waits for borrowed connections to come back, then closes the pool.
func (db *DB) Close() { db.pool.Close() }

// Ping checks that a connection can be borrowed and answers. /readyz uses it.
func (db *DB) Ping(ctx context.Context) error { return db.pool.Ping(ctx) }

// Pool is the underlying pool, for queries that need no transaction.
func (db *DB) Pool() *pgxpool.Pool { return db.pool }

// Collectors returns the pool and transaction metrics, for the server's
// Prometheus registry.
func (db *DB) Collectors() []prometheus.Collector {
	return []prometheus.Collector{newPoolCollector(db.pool), db.retries}
}

// RoleInfo describes who a connection really is, according to the database.
type RoleInfo struct {
	User           string
	ServerVersion  string
	Superuser      bool
	OwnsDatabase   bool
	OwnsTables     bool
	Runtime        bool // a member of mile_runtime
	Retention      bool // a member of mile_retention
	Backup         bool // a member of mile_backup
	RolesInstalled bool // db/roles.sql has run
}

// InspectRole asks the database who this connection is. The user name in the
// URL is not trusted: a swapped secret file would otherwise go unnoticed.
func InspectRole(ctx context.Context, db queryer) (RoleInfo, error) {
	var r RoleInfo
	err := db.QueryRow(ctx, `
		WITH installed AS (
		  SELECT count(*) = 3 AS ok FROM pg_roles
		  WHERE rolname IN ('mile_runtime', 'mile_retention', 'mile_backup')
		)
		SELECT current_user,
		       current_setting('server_version'),
		       coalesce((SELECT rolsuper FROM pg_roles WHERE rolname = session_user), false)
		         OR coalesce((SELECT rolsuper FROM pg_roles WHERE rolname = current_user), false),
		       pg_has_role(current_user, (SELECT datdba FROM pg_database WHERE datname = current_database()), 'MEMBER'),
		       EXISTS (SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		               WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p', 'v', 'm', 'S')
		                 AND pg_has_role(current_user, c.relowner, 'MEMBER')),
		       -- CASE, not AND: pg_has_role raises an error for a role that does not exist.
		       CASE WHEN installed.ok THEN pg_has_role(current_user, 'mile_runtime', 'MEMBER') ELSE false END,
		       CASE WHEN installed.ok THEN pg_has_role(current_user, 'mile_retention', 'MEMBER') ELSE false END,
		       CASE WHEN installed.ok THEN pg_has_role(current_user, 'mile_backup', 'MEMBER') ELSE false END,
		       installed.ok
		FROM installed`).Scan(&r.User, &r.ServerVersion, &r.Superuser, &r.OwnsDatabase, &r.OwnsTables,
		&r.Runtime, &r.Retention, &r.Backup, &r.RolesInstalled)
	if err != nil {
		return RoleInfo{}, fmt.Errorf("check the database role: %w", err)
	}
	return r, nil
}

// CheckRuntimeRole refuses to serve as anything but the application role
// (plan 4.6, ADR-08). A superuser or an owner can disable the triggers that
// keep the ledger append-only, a retention member can delete evidence, and a
// backup member can read the erasure log; serve needs none of that.
func CheckRuntimeRole(r RoleInfo) error {
	if !r.RolesInstalled {
		return errors.New("the MILE database roles do not exist: run db/roles.sql, then `mile migrate`")
	}
	var problems []string
	if r.Superuser {
		// A superuser passes every membership test, so name only the reason that matters.
		problems = append(problems, "is a superuser")
	} else {
		if r.OwnsDatabase {
			problems = append(problems, "owns the database (it is the migration role or a member of it)")
		} else if r.OwnsTables {
			problems = append(problems, "owns tables")
		}
		if r.Retention {
			problems = append(problems, "is a member of mile_retention")
		}
		if r.Backup {
			problems = append(problems, "is a member of mile_backup")
		}
		if !r.Runtime {
			problems = append(problems, "is not a member of mile_runtime")
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("MILE_DATABASE_URL connects as %q, which %s; serve must connect as the application role (mile_app, created by db/roles.sql)",
			r.User, strings.Join(problems, ", "))
	}
	return nil
}

// Connect opens a single connection, for commands that need no pool, such as
// migrate. It sets no time limits.
func Connect(ctx context.Context, url string) (*pgx.Conn, error) {
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		return nil, urlError(url)
	}
	setDefaults(cfg.RuntimeParams, map[string]string{"application_name": "mile"})
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect to the database: %w", err)
	}
	return conn, nil
}
