# Contributing to MILE (Milestones, Insight, Learning & Evidence)

Thank you for your interest in contributing to **MILE (Milestones, Insight, Learning & Evidence)**. MILE is a self-hosted, open-core intern management system that converts everyday task workflow movements into transparent, reviewable HR and mentorship evidence.

Before submitting a pull request, please review the repository boundary, the Developer Certificate of Origin (DCO) sign-off rule, and the verification gates below.

---

## 1. Repository Structure & Open-Core Licensing Boundaries

This repository is the whole Community edition, and every file in it is MIT-licensed. The Enterprise edition is built in a separate private repository that imports this module (ADR-06), so no proprietary code is ever contributed here.

| Path | Edition & License | Description |
| :--- | :--- | :--- |
| `cmd/mile/` | Community (MIT) | A thin `main` that calls `app.Main`. |
| `app/` | Community (MIT) | Exported entry point: `serve`, `migrate`, `version`, `help` (`backup`, `restore` and others in later phases). |
| `extension/` | Community (MIT) | Exported bridge for editions built in other repositories. Part of the public API: see §4. |
| `internal/` | Community (MIT) | Today: `config`, `api`, `observability`, `database`, `dbtest` (throwaway databases for tests; most packages use `dbtest/migrated`), `auth`, `authz`, `setup`. Planned (plan §6.1): `workflow`, `reason`, `hr`, `jobs`, `notify`, `retention`, `backup`, `realtime`. |
| `internal/authz/` | Community (MIT) | Who may do what. To change a permission, change the table in `docs/permissions.md` first; a test compares the two. |
| `internal/database/` | Community (MIT) | PostgreSQL connection pool, the start-up checks of the role and schema version, the migration runner behind `mile migrate`, and transactions with retry. The SQL migrations live in `internal/database/migrations/` and are embedded in the binary with Go's `embed` (no Goose). |
| `db/` | Community (MIT) | `SCHEMA.md` (the schema description), `roles.sql` (the database roles, run once by an administrator) and `query/` (SQL queries). |
| `internal/db/` | Community (MIT) | Go generated from `db/query/` by sqlc. Never edit it: change the query and run `make generate`. |
| `ui/` | Community (MIT) | SvelteKit static frontend (`mile-ui`) embedded into the Go binary. |
| `docs/`, `deploy/` | Community (MIT) | Architecture Decision Records (`docs/adr/`), governance docs (`docs/governance/`), operations runbooks (`docs/operations/`), and container/monitoring manifests. `IMS-GOV-01` §1 additionally calls for `CC-BY-4.0` on documentation prose, but no `CC-BY-4.0` notice exists in the repository yet, so everything here is MIT today (tracked in `docs/governance/LICENSING_BOUNDARIES.md` §5). |
| `test/extension-module/` | Community (MIT) | A separate Go module that CI builds from outside this repository (`make extension-test`). |

See `docs/governance/LICENSING_BOUNDARIES.md` for the licensing rules and how the boundary is checked.

---

## 2. Developer Certificate of Origin (DCO)

Every commit must be signed off under the [Developer Certificate of Origin 1.1](https://developercertificate.org/). By signing off, you certify that you wrote the change, or otherwise have the right to submit it, under this repository's MIT License.

Sign off by committing with `-s`:

```sh
git commit -s -m "fix(p2): retry a transaction on serialization failure"
```

This adds a trailer with the name and email from your Git configuration:

```text
Signed-off-by: Your Name <you@example.com>
```

CI rejects a pull request that contains a commit without a sign-off. To fix one, amend the last commit with `git commit --amend -s --no-edit`, or sign off a whole branch with `git rebase --signoff main`, then force-push the branch.

There is no Contributor License Agreement. Contributions stay under the MIT License. The Enterprise edition is built in a separate private repository that uses this repository as an MIT-licensed dependency, so it never needs to relicense contributed code.

---

## 3. Development Prerequisites

- **Go Toolchain:** Go `1.26.x`, latest patch (`go.mod` declares `go 1.26.0` as a minimum, not a pin; CI uses `go-version: 1.26.x`). Module path `github.com/Milestones-Insights-Learning-Evidence/MILE` per `D1`.
- **Formatting & Static Analysis:** `gofmt` (standard library), `go vet`, `staticcheck`, and `govulncheck`. Run `make vet` and `make staticcheck`.
- **Database (Phase 2+):** PostgreSQL 16, 17, 18 or 19, each tested in CI. PostgreSQL is the only service MILE depends on: background jobs, scheduling and the notification outbox also run on it (Phase 5).
- **Development database:** `make db-up` starts PostgreSQL from `deploy/docker-compose.yml` on `127.0.0.1:5432` (needs Docker with Compose v2). On first start it runs `db/roles.sql`, so the four MILE roles and an empty `mile` database exist; `make migrate` then applies the migrations. `deploy/dev.env` holds the matching connection URLs, with fixed development-only passwords that must never be used anywhere else; load it with `set -a; . deploy/dev.env; set +a` before `go run ./cmd/mile serve`. `make db-down` stops PostgreSQL and **deletes** the development database. Set `MILE_POSTGRES_IMAGE` before `make db-up` to try another supported version; the pinned images are listed in the `database` job of `.github/workflows/ci-license-gate.yml`.
- **Database tests:** the integration tests in `internal/database` skip unless `MILE_TEST_DATABASE_ADMIN_URL` (a superuser URL to the `postgres` database) is set; they create and drop their own throwaway databases. `make test-db` runs them against the development database with `MILE_TEST_REQUIRE_DATABASE=1`, which turns a missing database into a failure instead of a skip. `TestSchema` checks the rules in `db/SCHEMA.md` as each real role; add a step there for every rule you add to the schema. Its backup steps need a `pg_dump` at least as new as the server, so `make test-db` sets `MILE_TEST_PG_EXEC` to run it inside the database container.
- **Queries:** write SQL in `db/query/`, run `make generate` (needs Docker; sqlc runs from a pinned image), and commit the result. Change a task only inside `InBoardTx`, which takes the locks in the order `db/SCHEMA.md` requires.
- **Running tests on Windows:** Windows Smart App Control blocks the unsigned binaries that `go test` and `go install` build, including `gopls`. Either turn it off, or run the suite in a Linux container, which also matches CI. The race detector also needs cgo and a C compiler, so on Windows it is easiest in the container: `docker run --rm -v "${PWD}:/src" -v gomod:/go/pkg/mod -w /src golang:1.26 go test -race ./...`
- **Third-Party Dependency Policy (`NFR-03`):**
  - Distributed runtime dependencies must use approved permissive licenses (`MIT`, `BSD-2-Clause`, `BSD-3-Clause`, `Apache-2.0`, `ISC`, `PostgreSQL`).
  - Strongly reciprocal or source-available copyleft licenses (`GPL-2.0`, `GPL-3.0`, `AGPL-3.0`, `LGPL-*`, `SSPL-*`, `RSAL-*`, `EUPL-*`) are strictly prohibited in distributed artifacts.
  - If a PR modifies `go.mod` or `ui/package.json`, update `docs/governance/DEPENDENCY_LICENSES.md` and ensure `make license-check` passes.

---

## 4. The Edition Boundary and the Public API

There is one build and one binary. The Enterprise edition is a private repository that imports this module (ADR-06), so:

- **Never add Enterprise code here.** No `ee/` folder, no edition build tags, and no import of a private module. `make boundary-check` fails on an `ee/` folder or on a dependency on any other module of the MILE organisation; reviewers catch the rest.
- **`app/` and `extension/` are a public API.** The private repository builds on them, and code under `internal/` is invisible to it. A change to their exported names or behaviour can break the Enterprise edition: call it out in the pull request, add a `docs/CHANGELOG.md` entry, and keep `make extension-test` passing.
- **Add a registration point to `extension.Bridge` only with the subsystem it extends**, and record it in ADR-06.

---

## 5. Pull Request Verification Gates

Before opening or updating a pull request, run the full local verification suite via the `Makefile` (or equivalent Go commands):

```sh
# 1. Verify formatting (must produce zero unformatted files)
make fmt-check

# 2. Static analysis
make vet
make staticcheck

# 3. Verify the edition boundary: no ee/ folder, no other MILE organisation module
make boundary-check

# 4. Verify dependency licenses against the permissive allowlist
make license-check

# 5. Run unit tests, and the race detector (needs cgo; see section 3 for Windows)
make test
make test-race

# 6. Build and test an extension from a copy outside this module
make extension-test

# 7. Build the binary (./bin/mile)
make build

# 8. If you changed the schema, roles, queries or database code (needs Docker)
make generate-check
make db-up test-db
```

CI also:

- runs the race tests and the extension test against the development database, migrated with `mile migrate`, with `MILE_TEST_REQUIRE_DATABASE=1`, so the database integration tests cannot silently skip;
- runs four `Database Schema on PostgreSQL NN` jobs, for PostgreSQL 16, 17, 18 and 19, each pinned by digest: each applies the migrations, checks that a second `mile migrate` applies nothing, and runs the database integration tests, schema rules included;
- checks that `internal/db/` matches `db/query/` (`make generate-check`);
- checks the Prometheus configuration and alert rules with `promtool`, and loads the Grafana dashboard into Grafana;
- builds the container image and runs `deploy/smoke-test.sh` against it (locally: `make container-smoke`, which needs Docker). The script starts its own PostgreSQL with random role passwords and a TLS certificate, runs `migrate` and `serve` from the image in production mode, checks that a server that cannot be verified is refused, that `serve` refuses the migrator role, that `/readyz` turns `503` while the database is paused and `200` after, and that no password or token reaches a log;
- runs the tests in a container with no network, so a test or dependency that reaches outside fails; there is no database there, so the database integration tests skip;
- checks every commit for a DCO sign-off.

Maintainers: the four `Database Schema on PostgreSQL 16`, `17`, `18` and `19` checks should be required status checks on `main`, alongside the existing ones. A job name changes when its matrix changes, so update branch protection whenever a supported PostgreSQL version is added or dropped.

### Coding & Privacy Guidelines for Contributors
- **No Secrets or PII in Logs/Metrics:** Never log raw passwords, session tokens, database credentials, cryptographic keys, or free-text intern evaluation notes. Never use `user_id`, `task_id`, raw URLs, or email addresses as Prometheus metric labels (`mile_*`).
- **Specification Amendments:** Always check `docs/IMPLEMENTATION_PLAN.md` and `docs/adr/` before implementing domain rules. Where the implementation plan amends the original PDF specifications in `docs/specs/`, follow the recorded ADR and implementation plan contract.
