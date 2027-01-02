# MILE — Milestones, Insight, Learning & Evidence

**MILE (Milestones, Insight, Learning & Evidence)** is a self-hosted, open-core Intern Management System that turns everyday Kanban task movements into understandable, reviewable, and fair HR performance evidence.

Built as a single Go binary (`mile`) with an embedded static UI (arriving in Phase 4/8) and strict privacy-by-design controls, MILE is engineered so that **Community Edition** is fully deployable, monitorable, and recoverable on its own.

---

## Architecture & Open-Core Boundaries

This repository is the whole Community edition, and every file in it is MIT-licensed:

| Path | License | Responsibility |
| --- | --- | --- |
| `cmd/mile/` | MIT | A thin `main` that calls `app.Main`. |
| `app/` | MIT | Exported entry point: the `serve`, `migrate`, `version` and `help` commands (`backup`, `restore` and others in later phases). Background work runs inside `serve`; there is no separate worker process. |
| `extension/` | MIT | Exported bridge (`Bridge`, `Community()`) through which an edition built in another repository adds routes and features. The Community bridge adds nothing (ADR-06). |
| `internal/config/` | MIT | Validated environment configuration (`MILE_*` only), timeout bounds, and `_FILE` secret loading. |
| `internal/api/` | MIT | HTTP server, graceful drain lifecycle, security headers, request limits, and RFC 9457 Problem Details. |
| `internal/observability/` | MIT | Structured JSON logging (`log/slog`) and instance-scoped Prometheus metrics (`mile_*`). |
| `internal/auth/` | MIT | Signing in: password hashes (Argon2id), one-time tokens, sessions, and limits on wrong attempts. |
| `internal/authz/` | MIT | Who may do what: the code form of the permissions matrix in `docs/permissions.md`. |
| `internal/input/` | MIT | The rules for what people type: names, emails, passwords and identifiers. |
| `internal/people/` | MIT | Accounts and cohorts: invitations, joining, and who is an intern in which cohort. |
| `internal/setup/` | MIT | First-run setup: creates the first administrator, then the organisation and its department, each once. |
| `internal/database/` | MIT | PostgreSQL connection pool, the start-up checks of the role and schema version, the migration runner behind `mile migrate`, and transactions with retry. The SQL migrations are embedded in the binary from `internal/database/migrations/`. |
| `db/` | MIT | `SCHEMA.md` (the schema description), `roles.sql` (the database roles, run once by an administrator) and `query/` (the SQL that `make generate` turns into `internal/db/` with sqlc). |
| `ui/` | MIT | Static SvelteKit frontend (Phase 4). |
| `deploy/`, `docs/` | MIT | Prometheus/Grafana monitoring assets, operational runbooks, ADRs, and governance documentation. See `docs/governance/LICENSING_BOUNDARIES.md` §2 for the exact per-path mapping. |
| `test/extension-module/` | MIT | A separate Go module that CI builds from outside this repository to prove another repository can use `app` and `extension`. |

The Enterprise edition is not in this repository. It is built in a private repository that imports this module and registers its features through `extension` (ADR-06), and it verifies its licence offline with an Ed25519 key (ADR-08).

---

## Implementation Status

| Phase | Scope | Status |
| --- | --- | --- |
| **Phase 0** | Repository foundation, licensing boundaries, ADRs, CI, and strict config loader | Realigned with plan v4.1 and merged; owner's open items in `docs/gates/phase-0.md` |
| **Phase 1** | HTTP runtime (`mile serve`), graceful drain, RFC 9457 errors, `/healthz`, `/readyz`, `/metrics`, Prometheus/Grafana baseline, container image | Re-verified in CI: container smoke test and tests with no network; gate evidence in `docs/gates/phase-1.md` |
| **Phase 2** | PostgreSQL persistence: schema, database roles, append-only protection, migrations, and SQLc adapters | Merged and tested in CI on PostgreSQL 16 to 19; gate evidence in `docs/gates/phase-2.md` |
| **Phase 3** | Authentication (Argon2id, sessions, CSRF, basic OIDC), roles and permissions, and first-run setup | In progress: permissions, first-run setup and sign-in are built, through the API; accounts and invitations are next |
| **Phase 4** | First usable workflow slice: the board, task versioning (`409`), and reason prompts on backward moves (`428`) | Planned |
| **Phase 5** | Background work inside the server process: a PostgreSQL-backed job queue, scheduler, and notification outbox | Planned |
| **Phase 6–10** | HR review experience, retention and backup, Community release, Enterprise edition, release automation | Planned |

See [`docs/IMPLEMENTATION_PLAN.md`](docs/IMPLEMENTATION_PLAN.md) for full phase exit gates and specification amendments.

---

## Prerequisites & Building

- **Go**: `1.26+` (see `go.mod`; module `github.com/Milestones-Insights-Learning-Evidence/MILE`)
- **PostgreSQL**: 16, 17, 18 or 19. For development, Docker with Compose v2 runs one for you (see below).

### Build

```bash
go build -o bin/mile ./cmd/mile
./bin/mile version
# Output: mile dev (community)
```

### Run Tests

```bash
go test ./...
```

The database integration tests skip unless `MILE_TEST_DATABASE_ADMIN_URL` is set. With the development database running (see below), `make test-db` runs them, including the schema tests, which check the rules in `db/SCHEMA.md` as the real database roles.

The race detector (`go test -race ./...`) needs cgo and a C compiler. CI runs it on Linux; on Windows without a C compiler, run it in a container:

```bash
docker run --rm -v "${PWD}:/src" -v gomod:/go/pkg/mod -w /src golang:1.26 go test -race ./...
```

### Local Development Database

`deploy/docker-compose.yml` starts PostgreSQL on `127.0.0.1:5432` and, on first start, runs `db/roles.sql` to create the four MILE roles and an empty `mile` database. `deploy/dev.env` holds the matching connection URLs. Its passwords are fixed development-only values: never use them anywhere else.

```bash
make db-up                      # start PostgreSQL and wait until it is healthy
make migrate                    # apply the embedded migrations as mile_migrator
set -a; . deploy/dev.env; set +a
go run ./cmd/mile serve         # connects as mile_app
make db-down                    # stop it and DELETE the development database
```

Without `make`, the same steps are `docker compose -f deploy/docker-compose.yml up -d --wait`, then `go run ./cmd/mile migrate` and `go run ./cmd/mile serve` with `deploy/dev.env` loaded. Set `MILE_POSTGRES_IMAGE` before `make db-up` to try another supported PostgreSQL version.

### Run in a Container

An operator does three things, in this order: create the database roles once, apply the migrations with `migrate`, then run `serve`. Each command connects as a different role, and `serve` refuses to start as the owner of the database or if the schema is behind.

```bash
docker build -f deploy/Dockerfile --build-arg VERSION=dev -t mile:dev .

# 1. Once, as the PostgreSQL administrator: create the four roles and the empty `mile` database.
#    Generate a password for each role and keep them in your secret store.
psql "postgres://ADMIN@DBHOST:5432/postgres" \
  -v migrator_password="$MIGRATOR_PASSWORD" -v app_password="$APP_PASSWORD" \
  -v retention_password="$RETENTION_PASSWORD" -v backup_password="$BACKUP_PASSWORD" \
  -f db/roles.sql

# 2. The connection URLs, the metrics token, the setup secret and the certificate of the authority that issued your
#    database server's certificate, as files readable by user 10001.
mkdir -p secrets
cp /path/to/your-ca.crt secrets/db_ca.crt
printf '%s' "postgres://mile_migrator:$MIGRATOR_PASSWORD@DBHOST:5432/mile?sslmode=verify-full&sslrootcert=/run/secrets/db_ca.crt" > secrets/mile_migrator_url
printf '%s' "postgres://mile_app:$APP_PASSWORD@DBHOST:5432/mile?sslmode=verify-full&sslrootcert=/run/secrets/db_ca.crt" > secrets/mile_database_url
openssl rand -hex 32 > secrets/mile_metrics_token
openssl rand -hex 32 > secrets/mile_setup_secret

# 3. Apply the migrations, as mile_migrator. Run this again after every upgrade; a rerun applies nothing.
docker run --rm \
  -e MILE_ENV=production \
  -e MILE_DATABASE_MIGRATOR_URL_FILE=/run/secrets/mile_migrator_url \
  -v "$PWD/secrets/mile_migrator_url:/run/secrets/mile_migrator_url:ro" \
  -v "$PWD/secrets/db_ca.crt:/run/secrets/db_ca.crt:ro" \
  mile:dev migrate

# 4. Serve, as mile_app.
docker run --rm -p 127.0.0.1:8000:8000 \
  -e MILE_ENV=production -e MILE_APP_DOMAIN=mile.example.org \
  -e MILE_DATABASE_URL_FILE=/run/secrets/mile_database_url \
  -e MILE_METRICS_TOKEN_FILE=/run/secrets/mile_metrics_token \
  -e MILE_SETUP_SECRET_FILE=/run/secrets/mile_setup_secret \
  -v "$PWD/secrets/mile_database_url:/run/secrets/mile_database_url:ro" \
  -v "$PWD/secrets/mile_metrics_token:/run/secrets/mile_metrics_token:ro" \
  -v "$PWD/secrets/mile_setup_secret:/run/secrets/mile_setup_secret:ro" \
  -v "$PWD/secrets/db_ca.crt:/run/secrets/db_ca.crt:ro" \
  mile:dev
```

Replace `ADMIN` and `DBHOST` with your server's administrator and host name; `DBHOST` must be reachable from inside the container (a container on the same Docker network, or the server's address, not `127.0.0.1`). With `MILE_ENV=production`, both commands refuse to start unless the database URL uses `sslmode=verify-full`, which checks that the server's certificate comes from the authority in `sslrootcert` and carries the host name in the URL; `sslrootcert=system` trusts the public authorities instead. A database on the same machine is exempt. To accept an unverified connection, set `MILE_DATABASE_ALLOW_INSECURE=true`; each start then logs a warning. `migrate` logs `"schema up to date"` with the schema version and the number of migrations it applied.

The image listens on every interface of the container, so the metrics token is required; without it the container refuses to start and says how to fix it. `-p 127.0.0.1:8000:8000` keeps the port on this machine. Stop it with `docker stop -t 15` so it can finish draining. `make container-smoke` builds the image and runs the same smoke test as CI, which does all of the above against a throwaway PostgreSQL. See `docs/operations/monitoring.md` for details.

### Behind a Reverse Proxy

In production a reverse proxy gives MILE its HTTPS. Two settings belong together:

1. **Tell MILE which address is the proxy.** MILE sees every request come from the proxy, which reports the person's own address in the `X-Forwarded-For` header. Anyone can send that header, so MILE believes it only from the addresses in `MILE_TRUSTED_PROXIES`, for example `10.0.0.5` or `10.42.0.0/16`. List only proxies, never a range with ordinary computers in it. Without the setting MILE works, but every sign-in is recorded with the proxy's address, and the limits on wrong passwords treat everyone as one person.
2. **Let only the proxy reach MILE.** The list does not block anyone. Keep MILE on `127.0.0.1` when the proxy is on the same machine; otherwise use a private Docker network, a Kubernetes `ClusterIP` service with a NetworkPolicy, or a firewall rule. Someone who goes around the proxy sends their password unencrypted.

The proxy must pass the original host name on and add the client's address. For nginx:

```nginx
proxy_set_header Host $host;
proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
```

### First-run Setup

A new installation has no accounts and no organisation. They are created in two steps, each of which happens once:

1. **The first account.** Whoever knows the setup secret enters it with their name, email and password, and becomes the system administrator.
2. **The organisation.** At the first sign-in MILE asks for the organisation, its one department, the time zone and the working days, and opens nothing else until it has them. The administrator also becomes the HR and department administrator of that department.

The screens for both steps come later in Phase 3. Until then, send the forms yourself:

```bash
cat > setup.json <<'JSON'
{
  "setup_secret": "the content of secrets/mile_setup_secret",
  "name": "Mona Adel",
  "email": "mona@example.org",
  "password": "at least 12 characters"
}
JSON
curl -i -H "Content-Type: application/json" --data-binary @setup.json http://127.0.0.1:8000/api/v1/setup
rm setup.json   # it holds a password
```

The answer is `204` when the account exists, `403` for a wrong setup secret, `409` when there already is a first administrator, and `422` with the name of each field that cannot be used. The setup secret has no use afterwards; delete its file and remove its two lines from the command above.

Then sign in and create the organisation. Working days count from Sunday, `0`, to Saturday, `6`:

```bash
echo '{"email": "mona@example.org", "password": "at least 12 characters"}' > signin.json
curl -i -c cookies.txt -H "Content-Type: application/json" --data-binary @signin.json http://127.0.0.1:8000/api/v1/session
rm signin.json

curl -i -b cookies.txt -H "Content-Type: application/json" http://127.0.0.1:8000/api/v1/setup/organisation \
  --data-binary '{"organisation": "Acme", "department": "Engineering", "time_zone": "Africa/Cairo", "working_days": [0, 1, 2, 3, 4]}'
curl -b cookies.txt http://127.0.0.1:8000/api/v1/session              # who is signed in
curl -b cookies.txt -X DELETE http://127.0.0.1:8000/api/v1/session    # sign out
```

With `MILE_ENV=production` the session cookie works over HTTPS only, so use the address of your reverse proxy there. A session lasts 12 hours. After 10 wrong passwords for one account from one address, MILE refuses more for up to 15 minutes; there are higher limits for one address and for one account.

MILE never generates or logs a setup secret, because a log can be read by more people than should own the installation. Without `MILE_SETUP_SECRET` the server still starts, logs a warning, and refuses to create the first account.

### Invite People

Nobody can sign themselves up. An administrator creates the account, and MILE answers with a link that works once, within 7 days. Send it to the person in any way you like; no mail server is needed. The person opens it, chooses a password, and can then sign in. MILE stores only a hash of the link, so it shows the link once; for a lost link, make a new one, and the old one stops working.

An intern always belongs to a cohort, one intake with a first and a last day, so create that first. The screens for this come later in Phase 3. Until then, signed in as above:

```bash
api=http://127.0.0.1:8000/api/v1
json="Content-Type: application/json"
curl -b cookies.txt $api/session      # shows the department_id to use below

curl -b cookies.txt -H "$json" $api/cohorts \
  --data-binary '{"name": "Spring 2027", "department_id": "DEPARTMENT", "starts_on": "2027-02-01", "ends_on": "2027-04-30"}'
curl -b cookies.txt -H "$json" $api/invitations \
  --data-binary '{"name": "Omar Nabil", "email": "omar@example.org", "cohort_id": "COHORT"}'
curl -b cookies.txt -H "$json" $api/invitations \
  --data-binary '{"name": "Layla Hassan", "email": "layla@example.org", "roles": [{"role": "mentor", "department_id": "DEPARTMENT"}]}'
curl -b cookies.txt -X POST $api/people/PERSON/invitation      # a new link for someone who has not joined
```

The page behind the link does not exist yet, so for now the person sends the part after `#` and a password:

```bash
echo '{"token": "THE PART AFTER #", "password": "at least 12 characters"}' > join.json
curl -i -H "$json" --data-binary @join.json $api/join
rm join.json
```

Someone who forgot their password gets a link in the same way. It works once, within 24 hours, and choosing a new password signs them out everywhere:

```bash
curl -b cookies.txt -X POST $api/people/PERSON/password-reset      # then POST to $api/reset, like join above
```

Anyone signed in changes their own password with `PUT $api/session/password` and `{"current_password": "...", "new_password": "..."}`. Every other session of theirs ends. An administrator cannot make a reset link for their own account.

The roles are `mentor`, `department_admin`, `hr_admin` and `system_admin`; `docs/permissions.md` says who may give which.

---

## Running Locally

### CLI Subcommands

- `mile serve` *(default when no arguments are passed)*: Validates configuration, connects to PostgreSQL as the application role, and starts the HTTP runtime. It refuses to start if the role is a superuser, owns the database or a table, or belongs to `mile_retention` or `mile_backup`, or if the schema is behind (run `mile migrate` first).
- `mile migrate`: Applies the embedded schema migrations as the owner of the database, `mile_migrator` (`MILE_DATABASE_MIGRATOR_URL`). It refuses a superuser or any role that does not own the database. Safe to run again: a rerun applies nothing.
- `mile version`: Prints the version and edition (`community` for this repository's binary) without loading environment configuration.
- `mile help`: Prints command usage.

### Configuration Reference

MILE validates all settings at startup and fails fast on empty explicit variables or malformed values.

Secret-capable settings support `*_FILE` variants (up to 64 KiB, trailing `\r\n` stripped, mutually exclusive with the direct environment variable). Note that `MILE_LICENSE_FILE` is already a filesystem path and does not use a `_FILE` suffix.

**Only `MILE_*` variables are read.** Generic names such as `DATABASE_URL` or `HTTP_ADDR` are ignored entirely, so another process's environment can never reconfigure MILE: they neither override a `MILE_*` setting nor cause a startup conflict.

| Variable | `_FILE` Support | Default | Description |
| --- | --- | --- | --- |
| `MILE_ENV` | Yes | `development` | Deployment environment: `development`, `test`, or `production`. |
| `MILE_LOG_LEVEL` | Yes | `INFO` | Minimum structured JSON log level: `DEBUG`, `INFO`, `WARN`, or `ERROR`. |
| `MILE_APP_DOMAIN` | Yes | `localhost` | Public hostname (without scheme or path). Must not be `localhost` / loopback when `MILE_ENV=production`. |
| `MILE_HTTP_ADDR` | Yes | `127.0.0.1:8000` | TCP `host:port` bind address (`1–65535`). |
| `MILE_DATABASE_URL` | Yes | *(none; required)* | PostgreSQL connection URL (`postgres://` or `postgresql://`) for `mile serve`. Required since Phase 2. Must connect as the application role, `mile_app` (created by `db/roles.sql`). |
| `MILE_DATABASE_MIGRATOR_URL` | Yes | *(none; required by `migrate`)* | PostgreSQL connection URL for `mile migrate`, which reads only this setting. Must connect as the owner of the database, `mile_migrator`; never as a superuser. |
| `MILE_DATABASE_MAX_CONNS` | Yes | `10` | The most connections `mile serve` opens to PostgreSQL, from `2` to `100`. Provisional default; final sizing in Phase 8. |
| `MILE_DATABASE_ALLOW_INSECURE` | Yes | `false` | `true` lets `serve` and `migrate` run in production over a connection that does not verify the database server (see above). Each start logs a warning. |
| `MILE_LICENSE_FILE` | No *(is a path)* | `/etc/mile/mile_enterprise.lic` | Path to the Enterprise `.lic` file (verified in Phase 9). |
| `MILE_METRICS_TOKEN` | Yes | *(empty)* | Bearer token protecting `/metrics`. Must be `>= 32` non-whitespace characters when `MILE_ENV=production` or when `MILE_HTTP_ADDR` binds beyond loopback. |
| `MILE_SETUP_SECRET` | Yes | *(empty)* | Protects first-run setup: whoever sends it becomes the first administrator. At least 32 non-whitespace characters (`openssl rand -hex 32`). Without it the first account cannot be created; afterwards it does nothing. |
| `MILE_TRUSTED_PROXIES` | Yes | *(empty)* | Addresses or ranges of your reverse proxies, separated by commas. Only they are believed about a person's address (see "Behind a Reverse Proxy"). |
| `MILE_HTTP_READ_TIMEOUT_SEC` | Yes | `10` | Maximum duration (seconds) for reading an entire request. |
| `MILE_HTTP_READ_HEADER_TIMEOUT_SEC` | Yes | `5` | Maximum duration (seconds) allowed to read request headers. |
| `MILE_HTTP_WRITE_TIMEOUT_SEC` | Yes | `15` | Maximum duration (seconds) before timing out writes of the response. |
| `MILE_HTTP_IDLE_TIMEOUT_SEC` | Yes | `60` | Maximum duration (seconds) to wait for the next request on keep-alive connections. |
| `MILE_HTTP_SHUTDOWN_TIMEOUT_SEC` | Yes | `10` | Grace period (seconds) to drain active HTTP requests on `SIGINT` / `SIGTERM`. |
| `MILE_HTTP_MAX_BODY_BYTES` | Yes | `1048576` | Maximum allowed request body size in bytes (default 1 MiB). |

---

## Smoke Checks (`/healthz`, `/readyz`, `/metrics`)

With `mile serve` running on the default loopback address (`127.0.0.1:8000`):

```bash
# 1. Process liveness check
curl -i http://127.0.0.1:8000/healthz
# HTTP/1.1 200 OK
# {"status":"ok"}

# 2. Readiness check: pings PostgreSQL; 503 (application/problem+json) if it is unreachable or the server is draining
curl -i http://127.0.0.1:8000/readyz
# HTTP/1.1 200 OK
# {"scope":"database","status":"ready"}

# 3. Prometheus metrics (unauthenticated on loopback in development when MILE_METRICS_TOKEN is unset)
curl -s http://127.0.0.1:8000/metrics | grep -E "^mile_(build_info|process_start_time_seconds|http_|db_pool_)"
```

When `MILE_METRICS_TOKEN` is configured:

```bash
curl -s -H "Authorization: Bearer $MILE_METRICS_TOKEN" http://127.0.0.1:8000/metrics | head -n 25
```

---

## Documentation Index

- **Implementation Plan & Amendments**: [`docs/IMPLEMENTATION_PLAN.md`](docs/IMPLEMENTATION_PLAN.md)
- **Change History**: [`docs/CHANGELOG.md`](docs/CHANGELOG.md)
- **Operations & Monitoring Runbook**: [`docs/operations/monitoring.md`](docs/operations/monitoring.md)
- **Monitoring Assets**:
  - Prometheus scrape config: [`deploy/monitoring/prometheus.yml`](deploy/monitoring/prometheus.yml)
  - Prometheus alert rules: [`deploy/monitoring/alerts.yml`](deploy/monitoring/alerts.yml)
  - Grafana dashboard (`mile-phase1-runtime`): [`deploy/monitoring/grafana-dashboard.json`](deploy/monitoring/grafana-dashboard.json)
- **Architecture Decision Records**: [`docs/adr/`](docs/adr/)
- **Governance & Licensing**: [`docs/governance/`](docs/governance/), [`LICENSE`](LICENSE), [`CONTRIBUTING.md`](CONTRIBUTING.md), [`SECURITY.md`](SECURITY.md)
- **Source Specifications**: [`docs/specs/`](docs/specs/)
