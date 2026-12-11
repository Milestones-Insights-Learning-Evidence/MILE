# ADR-05: One server process with a PostgreSQL job queue

- Status: Accepted, 5 December 2026.
- Decisions: DEC25, DEC64 (decisions workbook v9)
- Plan: sections 4.3, 6.2 and 6.3; Appendix A (D3 withdrawn); Phase 5
- Supersedes: ADR-01 decision D3 (Valkey with `asynq`) and the separate `mile worker` process

## Context

The original blueprint ran background work on Redis with the `asynq` library, in a separate worker process. Redis 7.4 moved to licences that NFR-03 forbids. ADR-01 first replaced it with Valkey (D3), a permissively licensed fork, without testing whether `asynq` worked against it.

A second service has costs beyond its licence. The operator must run it, secure it, monitor it and back it up, and its contents fall under the retention and erasure rules like any other copy of personal data. MILE's first users run 5 to 30 interns on one server, and the product must work air-gapped. PostgreSQL is already required and already holds every record. DEC25 therefore drops the Redis family entirely.

## Decision

### 1. One process, one service

- `serve` runs the HTTP server and all background work in the same process. There is no `worker` subcommand and no separate worker process.
- A deployment is one binary plus PostgreSQL. MILE depends on no other service.

### 2. The queue is a table

- Jobs and outbox messages are rows in PostgreSQL. A business change and the notification intent it causes are committed in one transaction, so a committed change never loses its notification and a rolled-back one never sends one.
- Workers inside the process claim rows with `FOR UPDATE SKIP LOCKED` and a lease, so several workers, or several server processes, never take the same row.
- Each attempt is recorded. A failure backs off and retries. A row that exhausts its attempts stays in a failed state that an administrator can inspect and replay.

### 3. Delivery is at least once

- MILE does not claim exactly-once delivery to an external system. If the process crashes after Slack or the mail server accepted a message but before the row is marked done, the message is sent again. Handlers are written to tolerate that, and this limit is documented for operators.
- Within the database, handlers are idempotent: running a job twice leaves the same result as running it once.

### 4. Scheduling

- Sweeps (overdue nudges, retention runs, reminders and scheduled backups) are scheduled inside the process.
- The scheduler takes a PostgreSQL advisory lock before a sweep, so two processes started by accident, or several processes behind a load balancer, do not both run it.

### 5. Wake-ups

`LISTEN/NOTIFY` wakes idle workers when a row is added. It is a wake-up only, never the record of work: a worker that misses a notification finds the row on its next poll, and nothing is lost when no listener is connected.

### 6. What a job may hold

Job and outbox payloads hold record identifiers and codes only, never names, email addresses or typed text (DEC64). The database enforces the shape (ADR-08 section 4), so a retry can never recreate information that retention has erased.

### 7. Retention and visibility

- Delivered messages and finished jobs are deleted after 7 days, failed ones after 30. Idempotency keys are kept 24 hours (plan section 4.3).
- Queue depth, the age of the oldest pending outbox row, attempts and failures are exported as metrics, with alert rules and a dashboard panel (plan section 6.3; `deploy/monitoring/alerts.yml` lists them for Phase 5).

## Consequences

- One service to run, secure, monitor and back up. A backup of PostgreSQL is a backup of the queue too, and erasure has one store to cover.
- NFR-03 is met without depending on any Redis-compatible fork.
- Throughput is lower than a dedicated broker's. At MILE's scale the queue carries notifications and sweeps, not high-volume traffic, so PostgreSQL is far from its limit. Phase 10 measures this rather than assuming it.
- Queue tables churn, so they need prompt deletion of finished rows and autovacuum settings that keep up. Phase 5 covers both in its tests and runbook.
- A long job must renew its lease, or another worker may claim it after the lease expires. Handlers are written as short steps, and the lease length is a setting.
