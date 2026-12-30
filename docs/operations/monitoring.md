# MILE (Milestones, Insight, Learning & Evidence) Operations & Monitoring Guide

This document defines the observability contract (Phase 1, extended for the database in Phase 2) for **MILE (Milestones, Insight, Learning & Evidence)**, including health and readiness semantics, Prometheus metric definitions, label-cardinality and privacy protections, structured JSON logging rules, and alert troubleshooting runbooks.

Monitoring is a first-class Community capability (per `docs/IMPLEMENTATION_PLAN.md` Section 6.3). Every operator can inspect service health, HTTP behavior, and runtime resource usage without an Enterprise license.

---

## 1. Health, Readiness, and Metrics Endpoints

| Endpoint | Methods | Purpose | Behavior |
| --- | --- | --- | --- |
| `/healthz` | `GET`, `HEAD` | Process liveness probe | Returns `200 OK` with `{"status":"ok"}` as long as the HTTP server process is alive—even while draining during graceful shutdown. Do not point load-balancer traffic routing solely at `/healthz` if graceful drain isolation is required. |
| `/readyz` | `GET`, `HEAD` | Traffic readiness probe | Pings PostgreSQL on every request, with a short timeout. Returns `200 OK` with `{"scope":"database","status":"ready"}` when the database answers. Returns `503 Service Unavailable` (`application/problem+json`) when it does not (the cause goes to the server log as `"readiness check failed"`, never to the probe), and immediately when shutdown draining begins (`BeginShutdown()`). A database outage therefore takes the instance out of rotation without restarting it; `/healthz` stays `200`. |
| `/metrics` | `GET`, `HEAD` | Prometheus & OpenMetrics scrape endpoint | Exposes application, Go runtime, and OS process metrics from an instance-scoped Prometheus registry. Protected by loopback/token authorization rules (see below). |

### `/metrics` Authorization Rules

1. **Token Configured (`MILE_METRICS_TOKEN` non-empty)**:
   - Every scrape request (including from loopback) must provide `Authorization: Bearer <token>`.
   - Token verification compares SHA-256 digests using `crypto/subtle.ConstantTimeCompare`.
   - Missing or invalid credentials return `401 Unauthorized` with `WWW-Authenticate: Bearer realm="metrics"` and an RFC 9457 Problem Details body.
2. **Token Unset (`MILE_METRICS_TOKEN` empty — allowed in `development` / `test` on loopback only)**:
   - Startup validation rejects an empty `MILE_METRICS_TOKEN` when `MILE_ENV=production` or when `MILE_HTTP_ADDR` binds to a non-loopback address (such as `0.0.0.0:8000` or `:8000`).
   - When `MILE_METRICS_TOKEN` is unset in local development, `/metrics` inspects the socket peer (`r.RemoteAddr`) directly—never `X-Forwarded-For` or `X-Real-IP`—and rejects non-loopback peers with `403 Forbidden`.

### Containers and Compose

A container that serves published traffic must bind beyond loopback, so **the token is always required there**:

- The image sets `MILE_HTTP_ADDR=0.0.0.0:8000`. Inside a container, `127.0.0.1` is the container's own loopback, which a published port never reaches. Who can reach the port is decided by the publish option: `-p 127.0.0.1:8000:8000` for the host only.
- Supply `MILE_METRICS_TOKEN` (or `MILE_METRICS_TOKEN_FILE`) with at least 32 non-whitespace characters, for example `openssl rand -hex 32`. Prefer the `_FILE` form with a mounted secret so the value does not appear in `docker inspect` output or shell history. The file must be readable by user `10001`, which the server runs as.
- Without it the process exits at startup with a configuration error that names both settings and how to generate a token, rather than exposing an unauthenticated `/metrics`. This is intentional, not a bug.
- `deploy/Dockerfile` exposes port `8000` and ships a `HEALTHCHECK` against `/healthz`. Because `/healthz` stays `200` while the process drains, orchestrators that need drain-aware routing must probe `/readyz` instead.
- On `SIGTERM` the server drains for up to `MILE_HTTP_SHUTDOWN_TIMEOUT_SEC` (10 seconds by default). Docker kills a container 10 seconds after `SIGTERM` by default, so allow longer: `docker stop -t 15`, or `stop_grace_period: 15s` in Compose.
- Build with `--build-arg VERSION=<version>` so `mile version` and `mile_build_info` report it. `make container-smoke` builds the image and runs `deploy/smoke-test.sh`, the check CI runs on every pull request.
- `serve` also needs `MILE_DATABASE_URL` (or `MILE_DATABASE_URL_FILE`, which keeps the password out of `docker inspect`) connecting as the application role `mile_app` (in production with `sslmode=verify-full`; the warning `database server not verified` means someone set `MILE_DATABASE_ALLOW_INSECURE=true`), and a schema brought up to date by `mile migrate`. Without them it exits at startup with an error that names the problem: the role it connects as, or that `mile migrate` must run first.
- `deploy/docker-compose.yml` publishes PostgreSQL on `127.0.0.1` only; its fixed development passwords must never be exposed on a routable interface.

---

## 2. Metric Catalog

### Application Metrics (`internal/observability/metrics.go`)

| Metric Name | Type | Labels | Description |
| --- | --- | --- | --- |
| `mile_build_info` | Gauge | `version`, `edition` | Constant `1` identifying the running binary version and edition: `community`, or the name that an edition built on MILE reports through `extension.Bridge` (ADR-06). |
| `mile_process_start_time_seconds` | Gauge | *(none)* | Unix epoch timestamp (seconds) recorded when the `Metrics` registry is initialized. Used for cross-platform uptime (`time() - mile_process_start_time_seconds`) and restart detection (`changes(mile_process_start_time_seconds[15m])`). |
| `mile_http_requests_total` | Counter | `route`, `method`, `status` | Total completed HTTP requests. |
| `mile_http_request_duration_seconds` | Histogram | `route`, `method` | HTTP request execution latency in seconds using standard Prometheus buckets (`0.005` to `10` seconds). |
| `mile_http_requests_in_flight` | Gauge | *(none)* | Number of HTTP requests currently executing inside the server middleware. |

### Database Pool Metrics (`mile_db_pool_*`, Phase 2)

`mile serve` exports the statistics of its PostgreSQL connection pool, read at each scrape, under the `mile_db_pool_` prefix: the pool's maximum size (`MILE_DATABASE_MAX_CONNS`), connections in use, idle and being opened, connections borrowed, borrows that had to wait for a free connection and the time spent waiting, borrows abandoned, and connections opened and closed. The only labels are fixed sets (connection state, close reason), never anything taken from a request. The exact metric names are defined in `internal/database/metrics.go`; list them with:

```bash
curl -s -H "Authorization: Bearer $MILE_METRICS_TOKEN" http://127.0.0.1:8000/metrics | grep '^# HELP mile_db_pool_'
```

The default pool size of 10 is provisional; Phase 8 sizes it from these series. Connections in use staying at the maximum, or a rising count of waits, means requests are queuing for a connection.

### Standard Runtime Collectors

Each `observability.Metrics` registry also registers:
- **`collectors.NewGoCollector()`**: Exports `go_goroutines`, `go_memstats_alloc_bytes`, `go_memstats_heap_inuse_bytes`, `go_gc_duration_seconds`, and Go runtime scheduler statistics.
  - `go_gc_duration_seconds` is a **summary** that `client_golang` exports with the quantiles `0`, `0.25`, `0.5`, `0.75` and `1` only. There is no `quantile="0.99"` series; dashboards and alerts must use `quantile="0.75"` or `quantile="1"` (observed maximum pause), or switch to the `/metrics` runtime histogram `go_gc_pauses_seconds` if a true high percentile is required.
- **`collectors.NewProcessCollector()`**: Exports `process_cpu_seconds_total`, `process_resident_memory_bytes`, and `process_open_fds` on supported OS platforms (Linux/procfs).

### Label Cardinality & Privacy Policy

To prevent cardinality explosions and protect intern/mentor privacy (`docs/IMPLEMENTATION_PLAN.md` Sections 4 and 6.3):
- **`route`**: Bounded to registered `http.ServeMux` route patterns (e.g., `"/healthz"`, `"/readyz"`, `"/metrics"`) or the constant `"unmatched"` when no pattern matches (`""` or catch-all `"/"`). Raw request URLs and path parameters are **never** emitted as metric labels.
- **`method`**: Normalized via `observability.MethodLabel` to standard HTTP verbs (`GET`, `HEAD`, `POST`, `PUT`, `PATCH`, `DELETE`, `OPTIONS`, `CONNECT`, `TRACE`) or `"OTHER"`. Arbitrary client-supplied method strings cannot create new time series.
- **`status`**: Numeric HTTP status code (`200`, `404`, `409`, `428`, `500`, etc.).
- **Prohibited Labels**: User IDs, intern/mentor names, emails, task IDs, cohort IDs, query strings, client IP addresses, and any typed text (block notes, closure notes, comments) must never appear in metric labels.

### Distinguishing Expected Workflow Outcomes from Faults

In MILE's workflow engine (Phase 4+):
- **`409 Conflict`** indicates a stale board version when two users mutate a task concurrently.
- **`428 Precondition Required`** indicates a backward move held until the person making it picks a reason code. Nothing is committed until they do. From Phase 5 it also answers a person who still owes a reason for an unusual time (ADR-09). Whether repeated blocking also prompts is open item O31.
- Neither `409` nor `428` is a system fault. Dashboards (`deploy/monitoring/grafana-dashboard.json`) and alert rules (`deploy/monitoring/alerts.yml`) separate `409|428` domain responses from other `4xx` client errors and `5xx` server faults.

---

## 3. Structured JSON Logging & Request Correlation

All logs are written as single-line JSON records to `stderr` via Go's `log/slog.JSONHandler` (`internal/observability/logger.go`).

- **Server-Generated Request IDs**: Every HTTP request receives a cryptographically random 128-bit (32-character hex) ID generated by `crypto/rand`. Any client-supplied `X-Request-ID` header is ignored and overwritten so untrusted input cannot forge log correlation or inject fields.
- **Correlation**: The generated ID is returned to the client in the `X-Request-ID` response header, included as `request_id` in RFC 9457 Problem Details responses (`application/problem+json`), and logged as `request_id` on every request log line.
- **Redaction by Construction**:
  - Request access logs emit only `request_id`, `method` (normalized), `route` (matched pattern or `"unmatched"`), `status`, `duration_ms`, and response `bytes`.
  - Raw URL paths, query parameters, request headers (`Authorization`, `Cookie`), request bodies, and panic payloads are never logged.
  - `config.Config` implements `slog.LogValuer` (`LogValue()`) so accidental logging of the configuration struct emits only safe booleans (`database_configured`, `metrics_auth_configured`) and non-secret metadata.

---

## 4. Local Monitoring Quickstart

1. Start the development database, apply the migrations, and start the MILE HTTP runtime (see `README.md`, Local Development Database):
   ```bash
   make db-up
   make migrate
   set -a; . deploy/dev.env; set +a
   go run ./cmd/mile serve
   ```
2. Start Prometheus using the shipped configuration:
   ```bash
   prometheus --config.file=deploy/monitoring/prometheus.yml
   ```
3. Import `deploy/monitoring/grafana-dashboard.json` into Grafana and select your Prometheus data source.

---

## 5. Alert Runbooks

The following sections correspond to the `runbook_url` annotations in `deploy/monitoring/alerts.yml`.

Each `runbook_url` is an absolute link of the form
`https://github.com/Milestones-Insights-Learning-Evidence/MILE/blob/main/docs/operations/monitoring.md#<alertname-lowercased>`,
because Alertmanager and Grafana render that annotation as a clickable link and a
repository-relative path resolves against the alerting UI, not against this repository.
The heading anchors below are GitHub's auto-generated slugs, so **renaming an alert or
its heading breaks the link**: keep each heading as the bare alert name in backticks.
Explicit `{#anchor}` attributes are not Markdown and GitHub renders them as literal text,
which is why they are not used here.

### `MILETargetDown`

- **Condition**: `up{job="mile"} == 0` for 1 minute.
- **Impact**: Either the `mile` HTTP runtime process is down/unreachable, or Prometheus cannot authenticate/connect to `/metrics`.
- **Triage Steps**:
  1. Check whether the `mile` process or container is running and inspect its `stderr` JSON logs for `"startup or server failed"`.
  2. Probe liveness directly from the host:
     ```bash
     curl -i http://127.0.0.1:8000/healthz
     ```
  3. If `/healthz` returns `200 OK` but Prometheus still reports `up == 0`, test the `/metrics` endpoint with your configured bearer token:
     ```bash
     curl -i -H "Authorization: Bearer $MILE_METRICS_TOKEN" http://127.0.0.1:8000/metrics
     ```
  4. Verify that `MILE_METRICS_TOKEN` (or `MILE_METRICS_TOKEN_FILE`) matches the token in Prometheus `authorization.credentials_file`.

### `MILEHighServerFaultRate`

- **Condition**: HTTP `5xx` responses exceed 1% of total requests over 5 minutes (while request rate > 0.1 req/s). Expected `409`/`428` workflow responses and `4xx` client errors do not trigger this alert.
- **Impact**: Users are experiencing internal server errors (`500`) or service unavailability (`503`).
- **Triage Steps**:
  1. Check whether the instance is stuck in a prolonged drain state (`GET /readyz` returning `503`).
  2. Filter `stderr` JSON logs for `"status":500`, `"status":503`, or `"msg":"HTTP handler panicked"`:
     ```bash
     jq 'select(.status >= 500 or .msg == "HTTP handler panicked")' /var/log/mile/mile.log
     ```
  3. Use the `request_id` from affected client error responses (`application/problem+json`) to locate the exact server log entry.
  4. Look for queries PostgreSQL ended at a limit `serve` sets: SQLSTATE `57014` (a statement over 30 seconds), `55P03` (a lock wait over 5 seconds) and `25P03` (a transaction idle for 60 seconds). Another value can be set in the database URL, for example `&statement_timeout=60s`. Connect `serve` straight to PostgreSQL: PgBouncer is not tested, and by default it refuses these parameters.
  5. Check PostgreSQL: `GET /readyz` returns `503` while the database is unreachable, and the log carries `"msg":"readiness check failed"` with the cause. Check pool saturation in the `mile_db_pool_*` series: connections in use at the maximum, or a rising count of waits for a free connection.

### `MILEHighRequestLatencyP95`

- **Condition**: 95th percentile latency on any bounded `route` exceeds `500ms` over 5 minutes.
- **Impact**: Degraded responsiveness on API or health endpoints; risk of hitting `MILE_HTTP_WRITE_TIMEOUT_SEC` (default `15s`).
- **Triage Steps**:
  1. Open the **HTTP Request Latency (p50 / p95 / p99 by Route)** panel in Grafana (`uid: mile-phase1-runtime`) to identify which `route` is slow.
  2. Inspect **Process CPU & GC Pause Duration** and **Memory Allocation & Resident Heap** to rule out host CPU throttling or memory pressure.
  3. Correlate with **In-Flight HTTP Requests** to determine whether latency is caused by traffic saturation or downstream dependency contention: for PostgreSQL, compare the `mile_db_pool_*` time spent waiting for a free connection with the latency.

### `MILEFrequentProcessRestarts`

- **Condition**: `changes(mile_process_start_time_seconds[15m]) > 2`.
- **Impact**: Crash loop, OOM kills, failing liveness probes, or repeated configuration/deployment restarts.
- **Triage Steps**:
  1. Inspect container orchestrator / systemd exit codes for the `mile` service (`OOMKilled`, `exit code 1`, `SIGTERM`).
  2. Check JSON logs immediately preceding each startup message (`"msg":"HTTP runtime listening"`) for `"msg":"startup or server failed"` or `"msg":"HTTP shutdown started"`.
  3. Compare `process_resident_memory_bytes` and `go_memstats_heap_inuse_bytes` against container memory limits.

### `MILEHighInFlightRequests`

- **Condition**: `mile_http_requests_in_flight > 100` for 5 minutes.
- **Impact**: Request queuing or stalled handlers holding connections open.
- **Triage Steps**:
  1. Compare `mile_http_requests_in_flight` with `go_goroutines` and incoming request rate (`rate(mile_http_requests_total[5m])`).
  2. Check whether slow clients or large payloads are holding connections; verify `MILE_HTTP_READ_HEADER_TIMEOUT_SEC` (default `5s`), `MILE_HTTP_READ_TIMEOUT_SEC` (default `10s`), and `MILE_HTTP_WRITE_TIMEOUT_SEC` (default `15s`).
  3. In Phase 4+, note that long-lived SSE streams (`/api/v1/events`) will be tracked via dedicated realtime stream gauges so ordinary HTTP saturation remains distinct from active event subscriptions.
