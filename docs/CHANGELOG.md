# MILE (Milestones, Insight, Learning & Evidence) - Change History

This file records what the repository *was*, so that
[`IMPLEMENTATION_PLAN.md`](IMPLEMENTATION_PLAN.md) can describe only the intended end
state and the gates still to be met. Entries are historical: they are accurate as of
their stated date and are **not** descriptions of the current tree. Always recheck the
working tree before an implementation step rather than relying on a snapshot here.

---

## Pre-implementation baseline - 2026-10-31

Repository inspection before Phase 0 began. Every row below has since been superseded;
the "Superseded by" column records where the current behaviour lives.

| Area | State on 2026-10-31 | Superseded by |
| --- | --- | --- |
| Git | Initialized; single commit `b4afedd` (`first commit`). | Phase 0 and Phase 1 gate commits. |
| Go | `module mintern`, `go 1.22`; local toolchain `go1.27.2 windows/amd64`. | `module github.com/MOAJ-Mentor-of-all-Jacks/MOAJ`, `go 1.26.0` floor in `go.mod`, CI on `1.26.x`. |
| Entry point | `cmd/ims/main.go` held practice TCP code with syntax and identifier errors. | `cmd/moaj/main.go` (`serve`, `version`, `help`). |
| Config | Formatting, validation, secret loading, and a `.llc` license extension needed correction. | `internal/config` with strict validation, `_FILE` secrets, and the `/etc/moaj/moaj_enterprise.lic` default. |
| Empty Go files | 14 zero-byte files; `go build ./...` failed. | Zero-byte files removed in Phase 0; both build variants compile. |
| Infrastructure and UI | Scaffolds only - no migrations, queries, CI, container setup, or SvelteKit. | Phase 0 CI and `deploy/`; persistence is Phase 2 and the UI is Phase 4. |
| Documentation and licensing | README, CONTRIBUTING, root LICENSE, ADRs, and `ee/EULA.md` were empty. | Populated in Phase 0; see `docs/governance/`. |
| Specifications | Root PDFs duplicated `docs/specs/` byte-for-byte. | Root copies removed; `docs/specs/` is canonical. |

---

## Phase 0 and Phase 1 - 2026-11-01

Gate verification records for both completed phases are kept inline with their phase
sections in [`IMPLEMENTATION_PLAN.md`](IMPLEMENTATION_PLAN.md) §7, since each one is
the evidence for that phase's exit gate rather than a change description.

---

## Audit remediation - 2026-11-07

Findings F1-F11 from the 2026-11-06 review, applied before the first push to the remote:

| ID | Change |
| --- | --- |
| F1 | Grafana GC panel now queries the quantiles `client_golang` actually exports (`0.75` and `1`) instead of a non-existent `quantile="0.99"`. |
| F2 | **Breaking:** all unprefixed (`DATABASE_URL`, `HTTP_ADDR`, `REDIS_ADDR`, `APP_DOMAIN`, `HTTP_*_TIMEOUT_SEC`), `IMS_*`, and `MINTERN_LICENSE_FILE` aliases removed. Only `MOAJ_*` and its `_FILE` variants are read. Nothing had shipped under an earlier name, and an ambient `DATABASE_URL` alongside `MOAJ_DATABASE_URL` previously halted startup as "mutually exclusive". |
| F3 | CI selects Go with `go-version: 1.26.x` (`check-latest: true`) instead of `go-version-file: go.mod`, which pinned exactly `1.26.0`. |
| F4 | The PR-body CLA check is renamed to an advisory acknowledgement prompt and no longer claims to verify a signature; real enforcement stays blocked on the hosted CLA bot under `D17`. |
| F5 | `deploy/Dockerfile`: `EXPOSE` aligned to `8000`, `HEALTHCHECK` added, both stages pinned by patch tag and digest, and the `MOAJ_HTTP_ADDR` / `MOAJ_METRICS_TOKEN` requirements for container runs documented. |
| F6 | ADR-01 §3.1 points at the real flat monitoring filenames; the Compose header no longer references a non-existent `docker-compose.monitoring.yml`; `runbook_url` annotations are absolute links. |
| F7 | Compose publishes PostgreSQL and Valkey on `127.0.0.1` only, so the fixed development password is not reachable from the network. |
| F8 | `staticcheck` runs a second pass with `-tags ee` in CI and in the new `make staticcheck` target, so files behind `//go:build ee` are analysed. |
| F9 | Phase 1 record corrected (`./cmd/moaj`, `uid: moaj-phase1-runtime`); the pre-implementation snapshot moved into this changelog. |
| F10 | Partly addressed. Verified locally on Windows: `gofmt`, `go vet` (both tag sets), `go build` (both editions), `go test -count=1` (both tag sets), `staticcheck` (both tag sets), `govulncheck`, boundary-check, the license allowlist, YAML/JSON parse checks, and runbook-anchor resolution. Still unverified: `-race` (needs cgo/gcc, absent locally), `promtool check config/rules`, `go-licenses`, and a live Grafana import. See the outstanding-verification note in `IMPLEMENTATION_PLAN.md` §7 (Phase 1). |
| - | **Found while verifying F10 (not in the original review):** `make license-check` would have failed on the first CI run. It gated `go list -m all`, which reports the pruned module graph including ~23 test-only dependencies of dependencies (`stretchr/testify`, `alecthomas/kingpin`, `json-iterator/go`, ...) that are never linked into `bin/moaj`. It now gates `go list -deps` over both editions at `GOOS=linux GOARCH=amd64`, which resolves to exactly the ten modules in the allowlist. |
| F11 | Governance claims reworded to what is verifiable: Valkey/Asynq compatibility is stated as untested until Phase 5, CLA/PolyForm/ELv2 reuse terms are no longer asserted, and `deploy/` is MIT. |

---

## Phase 0 realignment - 2026-11-20

Work toward the reopened Phase 0 gate (plan v4.0, O30). In progress on branch `feat/p0-realignment`.

| Change | Detail |
| --- | --- |
| Plan v4.0 | Replaces version 2.1 at the same stable path, `docs/IMPLEMENTATION_PLAN.md`; the version is in its header. The former `D1`-`D17` are now Appendix A, so references to "§3.2 `D…`" in older documents mean Appendix A. Gate records move from the plan to `docs/gates/`. |
| ADR-07, ADR-08 | Added: boards, columns and moves; secrets and keys. `docs/SCHEMA.md` added (the plan calls it `db/SCHEMA.md`; it moves next to the migrations in Phase 2). |
| Valkey removed (`D3` withdrawn, DEC25) | `MOAJ_VALKEY_ADDR` removed from `internal/config` and its tests. Removed from README, SECURITY, CONTRIBUTING, `DEPENDENCY_LICENSES.md` and `docs/operations/monitoring.md`; ADR-01 records `D3` as withdrawn. Background work will run in PostgreSQL inside the server process (ADR-05). |
| CLA replaced by DCO | `CONTRIBUTING.md` §2 and `LICENSING_BOUNDARIES.md` now require a DCO sign-off on every commit; the CLA, the ICLA/CCLA comparison and the CLA-bot checklist items are gone. |
| `SECURITY.md` replaced | By the version written on 21 November (plan v4.1). It separates what the code protects today from the security design and its status, and states the known limits (DEC72, DEC75), the operator's responsibilities and the licence-key compromise procedure. Claims the code did not support are gone: wildcard-CORS and default-credential rejection, a 1-6 year retention window, and interns being unable to choose a reason. |
| `docs/operations/monitoring.md` | `428` describes the backward-move prompt only (the other triggers are O31); `OTHER` reason text removed (DEC11). |

---

## Rename to MILE - 2026-11-21

DEC83, plan v4.1. One change renames everything that said MOAJ.

| Before | After |
| --- | --- |
| Product name MOAJ (Mentor of all Jacks) | MILE (Milestones, Insight, Learning & Evidence) |
| Module `github.com/MOAJ-Mentor-of-all-Jacks/MOAJ` | `github.com/Milestones-Insights-Learning-Evidence/MILE` (the GitHub repository was renamed; GitHub redirects the old URL) |
| `cmd/moaj`, `bin/moaj`, `bin/moaj-ee` | `cmd/mile`, `bin/mile`, `bin/mile-ee` |
| `MOAJ_*` environment variables | `MILE_*` - **breaking** for any existing deployment configuration |
| `moaj_*` metrics, `MOAJ*` alert names, dashboard `uid: moaj-phase1-runtime` | `mile_*`, `MILE*`, `uid: mile-phase1-runtime` - **breaking** for stored metric history, saved queries and an already-imported dashboard |
| `/etc/moaj/moaj_enterprise.lic` | `/etc/mile/mile_enterprise.lic` |
| Compose database user, password and name `moaj` | `mile` (matches the Phase 2 schema's `mile` roles) |

`docs/SCHEMA.md` now matches `db/SCHEMA.md`. The plan and the entries above this one keep the old name, because they record history.

---

## Phase 0 completion - 2026-12-05

The remaining Phase 0 work items of plan v4.1. Gate evidence: [`docs/gates/phase-0.md`](gates/phase-0.md).

| Change | Detail |
| --- | --- |
| CI: DCO check | The advisory CLA job is replaced by `DCO sign-off on every commit`, which checks each commit a pull request adds for a `Signed-off-by` line carrying its author's email. Job names shortened so they can be required status checks. |
| Compose and alerts | The Valkey service and its header references removed from `deploy/docker-compose.yml`; the Phase 5 alert roadmap names the PostgreSQL job queue instead of Asynq. |
| Edition boundary (ADR-06) | **Breaking for anything built on the old layout.** `ee/`, the `ee` build tag, `bin/mile-ee`, `make build-ee`/`test-ee` and `internal/enterprise` are removed. New exported packages: `app` (`Main`, `Run`, `Options`, `Name`) and `extension` (`Bridge`, `Community()`). `cmd/mile` is a thin `main` that calls `app.Main`. The edition reported by `version` and `mile_build_info` is `community`; `enterprise-preview` no longer exists. An extension's route that conflicts with a core route is a start-up error, and an edition name outside `[a-z0-9-]{1,32}` is refused. `ee/EULA.md` is removed; the EULA belongs in the private repository, and the git history keeps the old text. |
| Out-of-module test | `test/extension-module` is a separate Go module. `make extension-test` copies it outside the repository, points it at the checkout and runs a test that registers a stub bridge and starts the server. CI runs it. |
| Boundary check | `make boundary-check` now fails if `ee/` exists or if any module of the MILE organisation other than this one is in the dependency graph. CI calls the Makefile target. |
| Monitoring checks in CI | New job `Monitoring Assets (promtool and Grafana)`: `promtool check config` and `check rules`, and a real Grafana that must load the dashboard with all its panels. |
| Security headers test | `TestSecurityHeaders` checks the CSP, `Referrer-Policy`, `X-Frame-Options`, `Permissions-Policy` and `nosniff` on success and error responses, and `Strict-Transport-Security` only over HTTPS. `SECURITY.md` moves the row from "Partly built" to "Built and tested". |
| `LICENSE` | Standard MIT text. The boundary notice excluding `ee/` is gone with the folder, and so is its claim that `docs/` and `deploy/` were available under `CC-BY-4.0`, which was never in effect (`LICENSING_BOUNDARIES.md` §2). |
| ADRs | ADR-03 rewritten for the backward-move prompt and renamed `ADR-03-backward-move-prompt.md`. New: ADR-04 (reason vocabularies, versions, confirmation, undo, block approval), ADR-05 (one process with a PostgreSQL queue), ADR-06 (edition boundary). ADR-01 item 6 superseded by ADR-06. ADR-02 corrected: erasure log written by the database, its copy in the backup folder, full replay on restore, backup lifetime, four roles, no `mile worker`. |
| Superseded scaffolds | `db/migrations/001_core_ledger.sql` and `db/query/ledger.sql` removed: placeholders for the old six-code design, replaced by the Phase 2 migrations. The UI prompt scaffold's comment now describes the reason lists. |
| Documents | README, CONTRIBUTING, `LICENSING_BOUNDARIES.md`, `DEPENDENCY_LICENSES.md`, `docs/operations/monitoring.md` and the dashboard description describe the two-repository layout and the single build. RS256 replaced by Ed25519 wherever the licence key is named. |

---

## Phase 1 re-verification - 2026-12-12

The Phase 1 work items of plan v4.1. Gate evidence: [`docs/gates/phase-1.md`](gates/phase-1.md).

| Change | Detail |
| --- | --- |
| Container listening address | **Changes how the image is run.** The image sets `MILE_HTTP_ADDR=0.0.0.0:8000`. Before, it listened on the container's own loopback, so a published port reached nothing. A metrics token is therefore always required in the container. |
| Start-up error for a missing token | The error names `MILE_METRICS_TOKEN` and `MILE_METRICS_TOKEN_FILE` and says how to generate a token (`openssl rand -hex 32`). Test: `TestPublicBindingWithoutTokenSaysHowToFix`. |
| Image build | `--build-arg VERSION` sets the version reported by `mile version` and `mile_build_info`. Builder on Go 1.26.12, both stages on Alpine 3.24.4, pinned by digest. `STOPSIGNAL SIGTERM`. New `.dockerignore` keeps `.git`, documents, secrets and `node_modules` out of the build context. |
| Container smoke test | `deploy/smoke-test.sh`: version, refusal to start without a token and the wording of that error, `/healthz`, `/readyz`, `/metrics` with no, a wrong and the right token, the `HEALTHCHECK`, a clean stop on `SIGTERM` with exit code 0, and no token in the logs. `make container` and `make container-smoke`. CI job `Container Smoke Test`. |
| Tests with no network | CI job `Tests With Outbound Traffic Blocked`: modules are downloaded first, then the tests run in a container with no network but loopback. The job fails if the network is reachable, so it cannot pass by accident. |
| CI lint | An unused loop variable removed from the monitoring job (`actionlint`). |
| Documents | README (running in a container), CONTRIBUTING (the CI checks), `docs/operations/monitoring.md` (listening address, token file owner, stop grace period, version build argument). |

---

## Phase 2 open questions answered - 2026-12-20

The owner answered O59 to O66 (O63 on 5 December). Each took the recommended answer, so the schema does not change.

| Item | Answer | Where recorded |
| --- | --- | --- |
| O59 | The review record is kept 12 months by default, like working evidence. | Plan 4.3, ADR-02, migration 0006 |
| O60 | The seven gap-filling rules of ADR-07 section 13 are confirmed. | Plan 3.2, ADR-07 |
| O61 | Backups are encrypted to a public key. | Plan 4.5 and 6.5, ADR-08, `SECURITY.md` |
| O62 | **Supported PostgreSQL versions: 16, 17, 18 and 19**, each tested in CI. 19 was added to the recommendation. | Plan 4.6, ADR-01, CONTRIBUTING, `SECURITY.md`, `db/SCHEMA.md` |
| O64 | Cohort length, membership end, undo window and settings limits are confirmed. | Plan 4.3 |
| O65 | A restore replays the whole erasure log. | Plan 4.5, ADR-08 |
| O66 | A fourth, read-only database role takes backups. | Plan 4.6, ADR-02, ADR-08 |
| Plan status | Sections 2 and 11 now show Phases 0 and 1 merged and Phase 2 next. | Plan |
| Schema on every supported version | Migrations applied, rolled back and reapplied, and all 133 schema tests passing, on PostgreSQL 16.16, 17.12, 18.7 and 19.0 (local runs; CI follows in Phase 2). | `db/SCHEMA.md` |
| Connection pool sizing | Deferred to Phase 8, when every user of a connection is known. Phase 2 builds the pool with a configurable maximum and a provisional default, and exports its metrics. | Plan, Phases 2 and 8 |
| Development database | `deploy/docker-compose.yml` moves from `postgres:16-alpine` to PostgreSQL 19.0 on Alpine 3.25, pinned by digest. | Compose file |

---

## Phase 2, first part: the database layer - 2026-12-23

On `feat/p2-persistence`. Plan v4.1 Phase 2; `db/SCHEMA.md`; threat model draft in `docs/threat-model.md`.

| Change | Detail |
| --- | --- |
| Migrations in the repository | **Breaking for anyone who ran the old loop.** The seven migrations live in `internal/database/migrations/`, under `internal/` so they are not exported (ADR-06). Only the `.up.sql` files are embedded. Migration 0001 adds `schema_migrations`, the migration history (in the data inventory, append-only by trigger, readable by the runtime and backup roles). `docs/SCHEMA.md` is removed; `db/SCHEMA.md` is the one copy. |
| `mile migrate` | Reads only `MILE_DATABASE_MIGRATOR_URL` (or `_FILE`). Refuses a superuser and any role that does not own the database. Holds a PostgreSQL advisory lock, applies each pending migration in its own transaction with its history row and SHA-256, and refuses a changed file or a database newer than the binary. Logs `schema up to date` with the version and the count applied. |
| `mile serve` needs a database | **Breaking:** `MILE_DATABASE_URL` (or `_FILE`) is required, connecting as `mile_app`; Unix-socket URLs (`?host=`) are accepted. `MILE_DATABASE_MAX_CONNS`, 2 to 100, defaults to 10 (provisional; sized in Phase 8). Before listening, serve asks PostgreSQL who it is connected as and refuses a superuser, an owner of the database or of any table, a member of `mile_retention` or `mile_backup`, a role outside `mile_runtime`, or a schema that does not match its build. |
| Readiness | `/readyz` pings the database with a 2-second limit: `200` with `"scope":"database"`, or `503` with the cause in the log only. `/healthz` is unchanged. |
| Transactions | `InTx` retries a deadlock (`40P01`) or serialization failure (`40001`) up to five attempts with jittered backoff, and always releases the connection, a panic included. |
| Metrics | `mile_db_pool_*` (size, connections by state, borrows, waits, wait time, abandoned borrows, connections opened and closed) and `mile_db_transaction_retries_total{reason}`. |
| Development database | `deploy/docker-compose.yml` creates the four roles from `db/roles.sql` on first start (`deploy/postgres-init/`), with development-only passwords matching `deploy/dev.env`. `make db-up`, `db-down`, `migrate`, `schema-test`, `test-db`. |
| CI | `verify` runs against a migrated database, with the integration tests required. New jobs `Database Schema on PostgreSQL 16`, `17`, `18`, `19`: migrate twice, the 133 schema tests, the Go database tests. The container smoke test gets a real database: migrate, refusal as the migrator role, readiness while the database is paused, no password in any log. |
| Tests | Go database tests against a real PostgreSQL: migrate, rerun, rollback and reapply, two runs at once, refused roles, a newer database, the start-up role check, a real deadlock retried, pool metrics. They skip without `MILE_TEST_DATABASE_ADMIN_URL` unless `MILE_TEST_REQUIRE_DATABASE=1`. |
| Dependencies | `github.com/jackc/pgx/v5` v5.13.0 (MIT) and its modules `pgpassfile`, `pgservicefile`, `puddle/v2` (MIT), `golang.org/x/sync`, `golang.org/x/text` (BSD-3-Clause), added to `DEPENDENCY_LICENSES.md` and the allowlist. |
| Documents | README, CONTRIBUTING, `docs/operations/monitoring.md`, `SECURITY.md`, `db/SCHEMA.md`, ADR-01, the data inventory in `docs/data-handling.md`, and the plan's Phase 2 status. New: `docs/threat-model.md`. |
| Decided, not built | TM-1 (26 December): production will require `sslmode=verify-full` to the database, except on the same machine or when the administrator explicitly accepts the risk. |

---

## Phase 2, second part: safe connections, queries and tests - 2026-12-26

On `feat/p2-queries`. Gate record: [`docs/gates/phase-2.md`](gates/phase-2.md).

| Change | Detail |
| --- | --- |
| Verified database connections (TM-1) | **Breaking in production.** With `MILE_ENV=production`, `serve` and `migrate` refuse to start unless the database URL verifies the server (`sslmode=verify-full`). A database on the same machine is exempt. `MILE_DATABASE_ALLOW_INSECURE=true` accepts the risk and logs a warning at each start. A missing or malformed `sslrootcert` file is named in the error. |
| Time limits (TM-2) | `serve` asks PostgreSQL to end a statement after 30 seconds, a lock wait after 5 and an idle transaction after 60. A value in `MILE_DATABASE_URL` wins. `migrate` has no limits. The values are reviewed in Phase 8. |
| sqlc | `db/query/` holds the SQL and `internal/db/` the generated Go. sqlc 1.32.0 runs from an image pinned by digest, with no network. `make generate` writes the code; `make generate-check`, run in CI, fails when it is out of date. Generated rows have no JSON tags, so a new column cannot reach a client by accident. |
| Write order | `InBoardTx` locks the board before a task, as `db/SCHEMA.md` requires, and `MustUpdate` turns an old version into `ErrStale` (`409`). First queries: lock a board, move a task, record the move. |
| Schema tests in Go | `db/test/schema_test.sh` is replaced by `TestSchema`, with the same 133 checks under the same names. Concurrency checks wait for a real lock instead of sleeping. `make schema-test` is gone: `make test-db` runs everything. |
| New tests | `TestSchemaScope`: boards, tasks and tags stay inside one department, and the settings log holds no secret. `TestDataInventoryDocument`: section 13 of `docs/data-handling.md` matches the database. The document used to cite a generator file that did not exist. |
| Container smoke test | Runs in production mode over TLS with a throwaway certificate authority. It checks that `sslmode=require` and a certificate for another name are refused. |
| Development settings | `deploy/dev.env` gains `MILE_TEST_DATABASE_RETENTION_URL` and `MILE_TEST_DATABASE_BACKUP_URL`, for the tests. |

---

## Phase 2 gate recorded, failed migrations tested - 2026-12-26

PR #6 merged as `1db749a`; CI passed on the pull request and on `main`.

| Change | Detail |
| --- | --- |
| Phase 2 gate | Passed ([`docs/gates/phase-2.md`](gates/phase-2.md)). The plan and README show Phase 2 merged and Phase 3 next. |
| Where the keys are kept | A spare master key is kept with the private backup key, offline and away from the backups. `SECURITY.md` section 7 said to keep the two keys apart; the other documents already said together. |
| Who runs a restore | `mile_migrator` runs `restore` as well as `migrate`. ADR-02 section 4.2 said `migrate` only. How the replay passes the triggers stays open (TM-8, Phase 7). |
| Threat model labels | Phase 2 defences are marked tested, or "Built" where no test aims at the threat (T48). |
| Failed migrations | New test `TestAFailedMigrationLeavesNothingBehind` (T35): a migration that fails in its SQL, or while its history row is saved, leaves nothing behind, and the next run continues from there. `Migrate` behaves as before. |

---

## Phase 3 begins: permissions - 2026-12-28

| Change | Detail |
| --- | --- |
| Permissions matrix | Agreed: [`docs/permissions.md`](permissions.md). 44 permissions by five roles, the scope of each, ten rules no role can change, and decisions PM-1 to PM-8. |
| `internal/authz` | Decides access from the matrix. A test compares the document and the code in both directions, and another tries every permission as every role. Nothing calls it yet; the first services of Phase 3 will. |
| Custom roles (O70) | Planned for Enterprise in Phase 9. Phase 3 checks permissions, not role names, so custom roles need no change to the checks. |
| Task timing | [ADR-09](adr/ADR-09-task-timing.md), accepted 29 December 2026: timed columns, a due date, hidden time limits, and a reason asked after an unusual time. It settles the time half of O31 and answers O67 to O69. Built in Phases 4 and 5; nothing in the schema changes yet. The matrix gains four permissions for it. |
| Migration `0008_identity` | Four tables: role history (`role_events`, with the view `user_roles`), identity-provider links, sessions, and invitation and reset links. The database keeps the last administrator who can sign in, ends access when an account is deactivated, and sets every expiry. New setting `session.lifetime_hours`: 12 by default, 1 to 168. |
| `internal/auth` | Argon2id password hashes (64 MiB, 3 passes, 4 threads: the second option of RFC 9106), at most four at a time, and random one-time tokens stored as SHA-256. A new password needs 12 characters. Nothing calls it yet. |
| Dependencies | New: `golang.org/x/crypto` v0.62.0 (BSD-3-Clause), for Argon2id. `golang.org/x/text` is now used directly, and it, `x/sync` and `x/sys` moved up with it. |

---

## First-run setup - 2026-12-31

PR #8 merged as `71db47f`.

| Change | Detail |
| --- | --- |
| First-run setup | Two steps in `internal/setup`, each one transaction that succeeds once, also when several people send it at the same moment. `POST /api/v1/setup` creates the first administrator from a name, an email and a password. The organisation, department, time zone and working days are asked at the first sign-in, so the first form stays short; that step has its rules and tests, and gets its route with sign-in. |
| `MILE_SETUP_SECRET` | New setting. The first account needs it, and without it the server starts, warns, and refuses to create one. The operator generates it; MILE does not, because a generated one would have to be printed in a log. |
| Requests from other sites | Refused with 403 for every request that changes something, from what the browser reports (`Sec-Fetch-Site`, `Origin`). No signing secret is needed, so ADR-08 no longer lists one. |
| API errors | A `422` answer names each field that cannot be used, with a fixed code that the interface will translate. |
| Tests | `internal/dbtest` creates the throwaway databases for every package. `make test-db`, CI and the container smoke test cover setup. |

---

## Sign-in - 2026-12-31

PR #9 (first-run setup) merged as `8678ec0`.

| Change | Detail |
| --- | --- |
| Sign-in and sessions | `POST`, `GET` and `DELETE /api/v1/session` sign in, show who is signed in with their roles, and sign out. A session is a random token in a cookie that no script can read; the database holds its hash. It lasts 12 hours, and ends at once when the account is deactivated. |
| Setup, second step | `POST /api/v1/setup/organisation`, for the signed-in system administrator. `GET /api/v1/session` says when it is still needed. |
| Limits | Wrong passwords are limited to 10 in 15 minutes for one account from one address, 50 from one address and 100 for one account; wrong setup secrets to 10 from one address. The counts are in memory. |
| `MILE_TRUSTED_PROXIES` | New setting (TM-10). MILE believes the `X-Forwarded-For` header only from the reverse proxies listed there. |
| Audit | Each sign-in and sign-out is recorded with its address. A failed one for an unknown account records nothing that was typed (DEC71). |
| Tests | `internal/dbtest/migrated` opens a throwaway database at the newest schema. |

---

## Invitations - 2027-01-01

PR #10 (sign-in) merged as `4356602`.

| Change | Detail |
| --- | --- |
| Invitations | `POST /api/v1/invitations` creates an account and answers with a one-time link, valid for 7 days. It is either an intern of a cohort or someone with roles; `docs/permissions.md` decides who may invite whom. `POST /api/v1/people/{id}/invitation` replaces a lost link. The link is shown once, and its secret part follows a `#`, which browsers never send to a server, so it reaches no log. |
| Joining | `POST /api/v1/join/owner` says whom a link is for, and `POST /api/v1/join` sets the password. A link works once. |
| Cohorts | `GET` and `POST /api/v1/cohorts`. An intern gets their access from a cohort, so one has to exist first. It gets the review days 30, 60 and 90. |
| Setup gate | Every route for signed-in people answers `409` until the organisation exists, except those of setup and of the session. |
| Migration `0009_join_and_cohort_audit` | Two audited events: `account.join` and `cohort.change`. |
| `internal/input` | The rules for names, emails and passwords, moved out of `internal/setup` so that every form uses the same ones. |
| Plan | Links will also be sent by email when a mail server is configured, in Phase 3 instead of Phase 5. Not built yet. |

---

## Passwords - 2027-01-01

| Change | Detail |
| --- | --- |
| Forgotten password | `POST /api/v1/people/{id}/password-reset` gives an administrator a link for the person, valid for 24 hours. `POST /api/v1/reset/owner` says whom it is for, and `POST /api/v1/reset` sets the new password. That ends all of the person's sessions. |
| Own password | `PUT /api/v1/session/password`, with the current one. Wrong ones count towards the limits of signing in. Every session and unused link of the person ends, and this browser gets a new session. |
| PM-9, agreed 2 January 2027 | No one makes a reset link for their own account. |
