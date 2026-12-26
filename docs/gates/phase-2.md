# Phase 2 gate record: persistence, schema and transactions

- Plan: `docs/IMPLEMENTATION_PLAN.md` v4.1, section 7, Phase 2
- Date: 2026-12-26; merged 2026-12-26
- Branches: `feat/p2-persistence` (PR #5, merged as `35cfe98`) and `feat/p2-queries` (PR #6)
- Commit: `1db749a`, the merge of PR #6 into `main`
- State: **passed. Every gate condition holds, and CI is green on the pull request and on `main`.**

## 1. Work items

| Plan work item | Result | Where |
| --- | --- | --- |
| Threat model from the inventory | Draft with 16 questions. TM-1 and TM-2 are decided and built; each other one names the phase that settles it. | `docs/threat-model.md` |
| Embedded migrations with an advisory lock | `mile migrate` | `internal/database/migrate.go` |
| sqlc and pgx | Generated from the migrations by a pinned sqlc; CI checks that the code is current. | `db/query/`, `internal/db/` |
| Connection pool, with a configurable maximum | Default 10, provisional. Phase 8 sizes it. | `internal/database/database.go` |
| Write order and retry | `InBoardTx` locks the board first; `InTx` retries deadlocks and serialization failures. | `internal/database/boardtx.go`, `tx.go` |
| `serve` refuses a privileged role | Superuser, owner, retention and backup roles | `CheckRuntimeRole` |
| Tests on every supported PostgreSQL version | Jobs `Database Schema on PostgreSQL 16`, `17`, `18` and `19` | CI |
| Schema tests in Go | All 133, under the same names, plus scoping tests | `internal/database/schema_test.go` |
| Database metrics | `mile_db_pool_*`, `mile_db_transaction_retries_total` | `internal/database/metrics.go` |
| Development database on localhost | `make db-up` | `deploy/docker-compose.yml` |

## 2. Gate conditions

| Condition | Evidence |
| --- | --- |
| Migrations apply on a clean database | `TestMigrateAFreshDatabaseThenNothing`; the container smoke test |
| Development rollback and reapply works | `TestDownMigrationsRollBackEverythingAndMigrateReapplies` |
| Append-only and scoping tests pass under the real runtime role | `TestSchema`, "append-only and privileges"; `TestSchemaScope` |
| Editing a reason code creates a new version and leaves recorded events unchanged | `TestSchema`, "reason code versioning" |
| Block and scope-change times can be stored and read back | `TestSchema`, "blocks, scope changes, closure" |
| The schema supports the planned erasure order | `TestSchema`, "erasure of one person on request" |
| Every table is in the data inventory | `TestSchema`, "data inventory"; `TestDataInventoryDocument` |
| A dump taken by the backup role restores cleanly | `TestSchema`, "backup and restore" |
| The data inventory, threat model and secrets inventory are written | `docs/data-handling.md` section 13, `docs/threat-model.md`, ADR-08 section 1 |
| The tests pass on every supported PostgreSQL version | Section 3 |
| `serve` refuses a privileged database role | `TestRuntimeRoleOnTheServer`; the container smoke test |

## 3. Commands and results

Local, 2026-12-26:

```
gofmt, go vet, staticcheck      clean
govulncheck                     no vulnerabilities found
go test -race ./...             ok, all packages, against PostgreSQL 19.0
go test ./... with no network   ok (the database tests skip there)
Database tests, on each of PostgreSQL 16.16, 17.12, 18.7 and 19.0:
  mile migrate, twice           7 migrations applied, then 0
  TestSchema                    133 of 133 steps passed
  all database tests            35 passed, 0 failed, 0 skipped
make extension-test             ok
sqlc diff                       no difference
deploy/smoke-test.sh            OK, in production mode over verified TLS
actionlint, shellcheck          clean
```

The converted schema tests were checked by breaking the schema. Each of these changes, made alone in a copy, failed the test written for it: no reason check, no last-tag check, no undo check, `TRUNCATE` allowed on one table, the erasure log readable by the application, no version check in the move, and no board lock before a move.

CI, `.github/workflows/ci-license-gate.yml`:

| Run | Event | Commit | Result |
| --- | --- | --- | --- |
| [51955347970](https://github.com/Milestones-Insights-Learning-Evidence/MILE/actions/runs/51955347970) | Pull request #5 | `0a319f3` | All ten jobs passed |
| [51977306674](https://github.com/Milestones-Insights-Learning-Evidence/MILE/actions/runs/51977306674) | Pull request #6 | `6bfa298` | All ten jobs passed, including the 133 schema tests in Go on PostgreSQL 16, 17, 18 and 19 |
| [52004487797](https://github.com/Milestones-Insights-Learning-Evidence/MILE/actions/runs/52004487797) | Push to `main` | `1db749a` | Passed; the DCO job runs on pull requests only, so it is skipped here |

## 4. Notes

1. **Two disagreements between documents, settled by the owner on 26 December 2026.** A spare master key is kept with the private backup key, away from the backups (`SECURITY.md` section 7 corrected). `mile_migrator` runs `restore` as well as `migrate` (ADR-02 section 4.2 corrected). Neither affects Phase 2 code.
2. **The first queries have no caller yet.** Phase 4 builds the board on them. They are here to prove the write order and the generated code against a real database.
3. **PgBouncer is not tested.** `serve` sends its time limits as connection parameters, which PgBouncer refuses by default.
4. **Backup tooling.** The backup tests need `pg_dump` at least as new as the server, so they run it inside the database container.
