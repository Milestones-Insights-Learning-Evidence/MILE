package database

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// poolCollector exports the pool's own statistics at each scrape. Phase 8 sizes
// the pool from them (plan Phase 8), so they show both how full the pool is and
// how often a request had to wait for a connection.
type poolCollector struct {
	pool *pgxpool.Pool

	maxConns     *prometheus.Desc
	conns        *prometheus.Desc
	acquires     *prometheus.Desc
	waits        *prometheus.Desc
	waitSeconds  *prometheus.Desc
	canceled     *prometheus.Desc
	opened       *prometheus.Desc
	closedByTime *prometheus.Desc
}

func newPoolCollector(pool *pgxpool.Pool) *poolCollector {
	d := func(name, help string, labels ...string) *prometheus.Desc {
		return prometheus.NewDesc("mile_db_pool_"+name, help, labels, nil)
	}
	return &poolCollector{
		pool:         pool,
		maxConns:     d("max_connections", "The most connections the pool may open (MILE_DATABASE_MAX_CONNS)."),
		conns:        d("connections", "Open connections by state: in_use, idle, or opening.", "state"),
		acquires:     d("acquires_total", "Connections borrowed from the pool."),
		waits:        d("acquire_waits_total", "Borrows that had to wait because no connection was free."),
		waitSeconds:  d("acquire_wait_seconds_total", "Time spent waiting for a free connection."),
		canceled:     d("acquires_canceled_total", "Borrows abandoned because the request gave up first."),
		opened:       d("connections_opened_total", "Connections the pool has opened."),
		closedByTime: d("connections_closed_total", "Connections closed by the pool, by reason: max_lifetime or max_idle.", "reason"),
	}
}

func (c *poolCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{c.maxConns, c.conns, c.acquires, c.waits, c.waitSeconds, c.canceled, c.opened, c.closedByTime} {
		ch <- d
	}
}

func (c *poolCollector) Collect(ch chan<- prometheus.Metric) {
	s := c.pool.Stat()
	gauge := func(d *prometheus.Desc, v float64, labels ...string) {
		ch <- prometheus.MustNewConstMetric(d, prometheus.GaugeValue, v, labels...)
	}
	counter := func(d *prometheus.Desc, v float64, labels ...string) {
		ch <- prometheus.MustNewConstMetric(d, prometheus.CounterValue, v, labels...)
	}
	gauge(c.maxConns, float64(s.MaxConns()))
	gauge(c.conns, float64(s.AcquiredConns()), "in_use")
	gauge(c.conns, float64(s.IdleConns()), "idle")
	gauge(c.conns, float64(s.ConstructingConns()), "opening")
	counter(c.acquires, float64(s.AcquireCount()))
	counter(c.waits, float64(s.EmptyAcquireCount()))
	counter(c.waitSeconds, s.EmptyAcquireWaitTime().Seconds())
	counter(c.canceled, float64(s.CanceledAcquireCount()))
	counter(c.opened, float64(s.NewConnsCount()))
	counter(c.closedByTime, float64(s.MaxLifetimeDestroyCount()), "max_lifetime")
	counter(c.closedByTime, float64(s.MaxIdleDestroyCount()), "max_idle")
}
