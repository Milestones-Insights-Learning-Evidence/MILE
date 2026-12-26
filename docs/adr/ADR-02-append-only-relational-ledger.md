# ADR-02: Append-only relational transition ledger and the retention-bounded privacy contract

- Status: Accepted, 1 November 2026. Corrected 5 December 2026 to match plan v4.1 and the Phase 2 schema: the erasure log is written by the database, a copy goes to the backup folder, a restore replays the whole log, and backups have a stated lifetime. The same correction drops the `mile worker` process (ADR-05), the 1–6 year retention window, the free-text `OTHER` reason, Community long-term aggregates and the "tamper-evident" claim, and adds the backup role. Corrected 26 December 2026: the migration role also runs `restore` (section 4.2). The git history keeps the first version.
- Decisions: DEC33, DEC38, DEC60 to DEC65, DEC72 (decisions workbook v9); O59, O65, O66
- Plan: sections 4, 5.1 and 6.2; Appendix A (D8 to D10)
- References: `IMS-BRD-1.0` (`BR-WF-03`, `NFR-02`, `NFR-04`), Blueprint v1.0 §2, `IMS-GOV-01` §5, ADR-07, ADR-08, `db/SCHEMA.md`

## Context

A task tracker that overwrites a `status` column loses the timing and the sequence of moves that a fair review needs. A document store keeps the events but loses foreign keys, transactions shared with the task row and query-level access control.

Because MILE records backward moves, reasons and blocked time about named interns, its database is a personnel record. Storage limitation (GDPR Article 5(1)(e)) and local labour law apply, and the original specifications overstated what hashing an intern's identifier achieves.

The Phase 0 review found four gaps in the specifications: two names for the duration field, no anchor event when a task is created, no answer to stale concurrent moves or to reliable notification, and the anonymity claim.

## Decision

### 1. A relational, append-only ledger in PostgreSQL

1. **State and ledger commit together.** Every task change runs in one transaction: the task row is updated with `WHERE version = <expected>`, its version rises by one, and the transition row and any other event rows are inserted (ADR-07 section 12).
2. **An anchor at creation.** Creating a task records an `enter` transition into its first column, so first-column time has an exact start (ADR-07 section 11).
3. **One duration name (D8).** The schema and the Go domain use `time_in_prev_state_ms`. API documentation maps it to `time_spent_in_previous_ms` in `BR-WF-03`.
4. **Transitions are events.** The `transitions` table holds `enter`, `move`, `undo` and `remap` rows; reasons, confirmations, undo links, blocks, scope changes and closures have their own event tables (`db/SCHEMA.md`).

## Specification amendments recorded in this ADR

### 2. Task-wide optimistic concurrency (HTTP 409)

- **Supersedes:** checking only the current column, or waiting for a timeout on stale board state.
- **Rule:** every change to a task raises its version, except reordering inside a column (DEC80). A request carries the version it expects and an idempotency key. A card moved A to B and back to A still has a new version, so a request carrying the old one is refused with `409` and the current task as the caller may see it. The client does not replay the stale move.

### 3. A durable notification outbox

- **Supersedes:** a bare de-duplication key with Slack or mail called directly from the request.
- **Rule:** a notification intent is written to an outbox table in the same transaction as the change that causes it. Workers inside the `serve` process deliver it later, with attempts, back-off and inspectable failures (ADR-05). Delivery to Slack or mail is at least once.

### 4. Privacy, retention and privilege-separated erasure

- **Supersedes:** the claim in Blueprint v1.0 and `IMS-GOV-01` §5.1 that replacing `intern_id` with a salted SHA-256 hash, while keeping task titles, timestamps and transition histories indefinitely, makes records anonymous. A rare task, an exact time or a small cohort can identify a person without a name (EDPB Guidelines 01/2025 on pseudonymisation).

**4.1 Retention is finite and cannot be switched off (D9, DEC22, DEC62).** The clock starts when a membership ends. Working evidence is erased 12 months after that by default, configurable from 1 to 120 months. The review record has its own period of 1 to 120 months, 12 by default (O59). Plan section 4.3 holds the full table, including accounts, operational rows and logs.

**4.2 Four database roles (plan section 4.6, O66).**

- The **migration** role owns the schema and is used only by the operator commands `migrate` and `restore`, never by `serve`.
- The **application** role used by `serve` may insert into the event tables but not update, delete or truncate them, which permissions and triggers both enforce. It owns nothing, cannot run DDL and cannot read the erasure log.
- The **retention** role is the only role that may delete evidence.
- The **backup** role reads every table and sequence and changes nothing.

`serve` refuses to start when connected as the migration role, an owner or a superuser. Nothing needs superuser rights.

**4.3 The erasure log is written by the database (DEC60).** The retention process declares its run first. The database writes an erasure-log entry on every delete of evidence or of an account, and refuses a delete with no declared run, so the log cannot be incomplete. The log holds table names, record identifiers, run identifiers and times only, and can never be changed (ADR-08 section 7).

**4.4 A copy of the log goes to the backup folder.** At every retention run and every backup, the server writes the erasure log to the backup folder as JSON lines with a SHA-256 checksum file. It holds no personal content, so it is not encrypted, and it stays readable even if a key is lost.

**4.5 A restore replays the whole log (O65).** Before access reopens, a restore replays every erasure-log entry in order, not only the entries newer than the dump. Identifiers are random and never reused (DEC60), so replaying an entry whose record is already gone does nothing, and a time filter could miss an erasure whose transaction was still open when the dump was taken. The restore also revokes every session and unused sign-in link and cancels messages that were waiting in the dump (plan section 4.5).

**4.6 Backups have a stated lifetime (DEC33).** Backups are encrypted (ADR-08 section 5), written to a folder the customer chooses, kept for 30 days by default and pruned on schedule. The lifetime applies to every copy; the operator guidance says so, because copies made outside the software are beyond its reach.

**4.7 No free text in reasons, no Community aggregates.** Reasons are codes only, with no `OTHER` explanation to erase (DEC11, ADR-04). The Community edition stores no long-term aggregate: cohort baselines are computed when shown, under small-group rules (D10, DEC63). The Enterprise cohort comparison keeps only approved aggregates, with small groups suppressed or combined.

## Consequences

### Positive

- **Append-only for the application.** During retention, a bug or a compromised application connection cannot alter or delete a recorded move, because the application role has no right to.
- **A defensible privacy position.** Finite retention, role separation, an erasure log with no content and a human-written return-offer decision fit storage limitation and Article 22.
- **No silent conflicts or lost intents.** Versions turn concurrent moves into `409`, and the outbox commits every notification intent with its change.

### Limits, stated plainly (DEC72)

- A database owner or superuser can still change records undetected. The first release has no tamper-evident chain, and the documents say so (`SECURITY.md` section 6).
- Copies outside the software, such as sent messages, downloaded exports and operators' own backup copies, are not erased by it.

### Trade-offs

- Foreign keys, delete order and grants had to be designed before any feature, so that retention can remove expired records without breaking references or touching an intern's other active memberships. The Phase 2 schema does this, and `TestSchema` (`internal/database/schema_test.go`) tests it.
