package database

import (
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"
)

// TestInTxRecoversFromARealDeadlock makes two transactions lock two rows in
// opposite orders. PostgreSQL aborts one of them with 40P01; InTx must run it
// again so that both changes are committed.
func TestInTxRecoversFromARealDeadlock(t *testing.T) {
	t.Parallel()
	tdb := newTestDB(t)
	ctx := testContext(t)
	admin := connect(t, ctx, tdb.admin)
	if _, err := admin.Exec(ctx, `CREATE TABLE scratch (id int PRIMARY KEY, hits int NOT NULL);
		INSERT INTO scratch VALUES (1, 0), (2, 0)`); err != nil {
		t.Fatal(err)
	}
	// The superuser, because only a superuser may lower deadlock_timeout.
	db, err := Open(ctx, tdb.admin, PoolOptions{MaxConns: 4})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)

	// Each transaction signals once it holds its first row, then waits for the
	// other to hold its own, so both then ask for a row the other has locked.
	holding := []chan struct{}{make(chan struct{}), make(chan struct{})}
	order := [][2]int{{1, 2}, {2, 1}}
	errs := make([]error, 2)
	attempts := make([]int, 2)
	var wg sync.WaitGroup
	for i := range 2 {
		wg.Go(func() {
			errs[i] = db.InTx(ctx, pgx.TxOptions{}, func(tx pgx.Tx) error {
				attempts[i]++
				// Detect the deadlock after 50ms instead of the default 1s.
				if _, err := tx.Exec(ctx, `SET LOCAL deadlock_timeout = '50ms'`); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE scratch SET hits = hits + 1 WHERE id = $1`, order[i][0]); err != nil {
					return err
				}
				if attempts[i] == 1 {
					close(holding[i])
					select {
					case <-holding[1-i]:
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				_, err := tx.Exec(ctx, `UPDATE scratch SET hits = hits + 1 WHERE id = $1`, order[i][1])
				return err
			})
		})
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("transaction %d: %v", i, err)
		}
	}
	if got := metricValue(t, db.retries, "deadlock"); got < 1 {
		t.Errorf("mile_db_transaction_retries_total{reason=\"deadlock\"} = %v; want at least 1", got)
	}
	if attempts[0]+attempts[1] < 3 {
		t.Errorf("attempts = %v; one transaction must have run again", attempts)
	}
	var first, second int
	if err := admin.QueryRow(ctx, `SELECT (SELECT hits FROM scratch WHERE id = 1), (SELECT hits FROM scratch WHERE id = 2)`).Scan(&first, &second); err != nil {
		t.Fatal(err)
	}
	if first != 2 || second != 2 {
		t.Errorf("hits = %d, %d; want 2, 2: both transactions committed exactly once", first, second)
	}
}

func TestPoolMetrics(t *testing.T) {
	t.Parallel()
	tdb := newTestDB(t)
	ctx := testContext(t)
	db, err := Open(ctx, tdb.app, PoolOptions{MaxConns: 3})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	registry := prometheus.NewPedanticRegistry()
	registry.MustRegister(db.Collectors()...)

	borrowed, err := db.Pool().Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	values := gatherPool(t, registry)
	if values["max_connections"] != 3 {
		t.Errorf("mile_db_pool_max_connections = %v; want 3", values["max_connections"])
	}
	for _, state := range []string{"in_use", "idle", "opening"} {
		if _, ok := values["connections/"+state]; !ok {
			t.Errorf("mile_db_pool_connections has no state=%q series", state)
		}
	}
	if values["connections/in_use"] != 1 || values["acquires_total"] < 1 || values["connections_opened_total"] < 1 {
		t.Errorf("while one connection is borrowed: %v", values)
	}

	borrowed.Release()
	values = gatherPool(t, registry)
	if values["connections/in_use"] != 0 || values["connections/idle"] < 1 {
		t.Errorf("after the connection is returned: in_use %v, idle %v; want 0 and at least 1", values["connections/in_use"], values["connections/idle"])
	}
}

// gatherPool returns the mile_db_pool_* values, keyed by name without the
// prefix, with "/label" appended for labelled series.
func gatherPool(t *testing.T, g prometheus.Gatherer) map[string]float64 {
	t.Helper()
	families, err := g.Gather()
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]float64{}
	const prefix = "mile_db_pool_"
	for _, f := range families {
		name, ok := strings.CutPrefix(f.GetName(), prefix)
		if !ok {
			continue
		}
		for _, m := range f.GetMetric() {
			key := name
			for _, l := range m.GetLabel() {
				key += "/" + l.GetValue()
			}
			values[key] = m.GetGauge().GetValue() + m.GetCounter().GetValue()
		}
	}
	return values
}
