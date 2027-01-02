# Threat model

- Status: Draft for Phase 2, 23 December 2026. Phase 8 updates it and adds the operator hardening guide (plan Phase 8, O18).
- Required by: plan Phase 2, "Write the threat model from the inventory (DEC45, O18)", and the Phase 2 gate.
- Sources: `docs/IMPLEMENTATION_PLAN.md` v4.1 (cited as "plan"), `docs/data-handling.md` draft 0.1 ("data-handling"), `SECURITY.md`, ADR-01 to ADR-09, `db/SCHEMA.md`, `db/roles.sql`, the migrations in `internal/database/migrations/`, `internal/config`, `internal/api`, `internal/database`, `deploy/Dockerfile`, `docs/operations/monitoring.md`, and the Phase 0 and Phase 1 gate records.

This document is for two readers: a maintainer deciding how to build a feature safely, and a customer's security reviewer deciding whether to run MILE. It does not add decisions. Where the sources leave something undecided, section 8 lists it as an open question.

## 1. Scope, status and method

### 1.1 What it covers

The Community edition in this repository, as designed in plan v4.1 and built up to Phase 2. It models features of later phases where the design already exists, and marks them as planned. The Enterprise edition is covered only where it touches this repository: the edition boundary and the extension bridge (ADR-06).

### 1.2 Status labels

| Label | Meaning |
| --- | --- |
| Tested | In the repository, with tests that run in CI. |
| Schema-tested | In the migrations. The 133 schema tests pass on PostgreSQL 16 to 19 under the real roles, in CI (`db/SCHEMA.md`, O62). |
| Built (Pn) | In the repository since phase n, with no test aimed at this threat. |
| Designed | Accepted in the plan or an ADR. No code yet. |
| Planned (Pn) | Work item of phase n, with no design detail beyond the plan. |
| Open | Not decided. Section 8 lists it. |

### 1.3 Method

1. List the assets from the data inventory (data-handling §13, the `data_inventory` table) and the secrets inventory (ADR-08 §1).
2. Draw the trust boundaries: places where data or control passes between parties that trust each other differently.
3. For each boundary, list threats by STRIDE (spoofing, tampering, repudiation, information disclosure, denial of service, elevation of privilege), with the mitigation, where it is enforced, its status and the residual risk.

Enforcement is tagged by where it lives: **DB** (trigger, grant or check in PostgreSQL), **App** (Go code), **Config** (start-up validation), **CI**, or **Ops** (the operator's duty).

### 1.4 Out of scope

- **The customer's own database administrator.** A database owner or superuser can disable triggers and alter rows undetected. The schema protects against the application role and against mistakes, not against the customer's DBA. The first release has no tamper-evident chain (DEC72, `db/SCHEMA.md` "Known limits", `SECURITY.md` §6).
- **An already compromised administrator or database owner account**, and findings that need physical access to the server, as vulnerability reports (`SECURITY.md` §9). A stolen disk and a stolen backup are still modelled, because the key design depends on them (ADR-08).
- **The customer's deployment**: reverse proxy, TLS configuration, host, network, PostgreSQL server hardening, patching and disk encryption (`SECURITY.md` §7, §9).
- **Third-party services** an administrator connects, such as Slack or an identity provider (`SECURITY.md` §9). What MILE sends to them is in scope.
- **Enterprise-only features**: the licence, slots, SAML, SCIM, audit streaming, connectors, several departments (plan 3.1, Phase 9).
- **Volumetric denial of service** against one installation, and social engineering (`SECURITY.md` §9).
- **Lawful use of the data** and what people choose to type (DEC7, data-handling §12).

## 2. System overview and trust boundaries

One binary, `mile`, plus PostgreSQL (ADR-01, ADR-05). `serve` runs the HTTP server and all background work in one process: workers, the outbox and the scheduler (ADR-05 §1). Operator commands run from the same binary: `migrate` now; `backup`, `restore`, `verify-backup`, `rotate-master-key` and `support-bundle` later (plan 6.1). The web interface is embedded and loads nothing from other origins (plan 4.1). The customer runs everything and holds every key (DEC6, DEC32).

```mermaid
flowchart LR
    subgraph usr["Users: intern, mentor, HR, administrators"]
        B["Browser"]
    end
    subgraph net["Customer's network"]
        P["Reverse proxy with TLS<br/>(customer's)"]
        subgraph host["Application host"]
            S["mile serve<br/>HTTP, workers, scheduler"]
            C["Operator CLI<br/>migrate; later backup, restore,<br/>verify-backup, rotate-master-key"]
        end
        D[("PostgreSQL<br/>mile_migrator, mile_app,<br/>mile_retention_job, mile_backup_job")]
        F["Backup folder<br/>encrypted dumps, erasure-log copies"]
        K["Offline keys<br/>master key, backup private key"]
        M["Prometheus"]
        L["Log system"]
    end
    X["If configured: mail server, Slack,<br/>OIDC provider; later S3, trace collector"]
    B -- "TB1 HTTPS" --> P
    P -- "TB1 HTTP" --> S
    S -- "TB2 mile_app pool" --> D
    C -- "TB3 mile_migrator, later mile_backup_job" --> D
    S -- "TB4" --> F
    C -- "TB4" --> F
    K -. "TB4 restore, verify-backup" .-> C
    M -- "TB5 bearer token" --> S
    S -- "TB5 stderr" --> L
    S -. "TB6 only if configured" .-> X
```

| Boundary | Between | What crosses it | State today |
| --- | --- | --- | --- |
| TB1 | Browser, reverse proxy and `serve` | Sign-in, every user action, live updates | HTTP runtime, headers and limits built (Phase 1). Sign-in Phase 3; the board Phase 4. |
| TB2 | `serve` and PostgreSQL | All reads and writes of the running server | Pool, role check, schema check and retries built and tested (P2). |
| TB3 | Operator CLI and PostgreSQL | Schema changes; later dumps and restores | `migrate` built and tested (P2). Backup and restore Phase 7. |
| TB4 | The server or CLI, the backup folder and key storage | Encrypted dumps, erasure-log copies, keys | Phase 7 (ADR-08 §5 to §7). |
| TB5 | `serve` and the customer's monitoring and logs | Metrics, logs | Built and tested (Phase 1). |
| TB6 | `serve` and configured outbound destinations | Notifications, sign-in requests; later backups and traces | Phases 3, 5 and 10 (plan 4.1). Nothing leaves by default. |
| TB7 | Source, dependencies, CI and release files | The code that runs at the customer | CI checks built (Phases 0 and 1). Release signing Phase 8. |
| TB8 | Core code and code registered through the bridge | Routes; later migrations, settings, job handlers, UI | Route registration built; more points arrive with their phases (ADR-06 §5). |

## 3. Assets

### 3.1 Data

Every table has one of five retention classes (plan 6.6 rule 6, DEC62). The data inventory lists every table (data-handling §13).

| Code | Class | What it holds | Sensitivity |
| --- | --- | --- | --- |
| C1 | Working evidence | Tasks and their text, assignments, transitions, reasons, confirmations, undo links, blocks and approvals, scope changes, closures, tag and edit history; later comments, notebooks, 1-on-1 agendas | Restricted personnel evidence. Typed text can hold anything (data-handling §12). Notebook notes are encrypted (DEC16). |
| C2 | Review record | Memberships now; frozen reviews, amendments, assessments, self-appraisals and the recommendation from Phase 6 | Restricted. Decides return offers. |
| C3 | Accounts and sign-in | Display name, work email, Argon2id hash or IdP subject, state; from Phase 3 sessions with IP address, invitation and reset links (DEC59, DEC71) | Personal data. Tokens stored as hashes (DEC65). |
| C4 | Operational | Audit log, jobs, outbox, idempotency keys; later in-app notifications | Identifiers and codes only (DEC64). |
| C5 | Permanent | Installation, organisation, structure, workflow versions, reason code sets, settings and their change log, setting limits, the erasure log, the data inventory, the migration history | No personal content, except author links that erasure empties (DEC61). Settings hold encrypted secrets. |

### 3.2 Secrets

From ADR-08 §1. Every new secret is added there first (plan 6.5).

| Code | Secret | Where it lives | What its loss or theft gives |
| --- | --- | --- | --- |
| K1 | Credential of `mile_migrator` | Environment or `_FILE`, for `migrate` (`MILE_DATABASE_MIGRATOR_URL`) | Owner rights: can disable every trigger and change any row (DEC72). |
| K2 | Credential of `mile_app` | Environment or `_FILE` for `serve` (`MILE_DATABASE_URL`) | Read access to everything but the erasure log; insert new events; no rewrite of history. |
| K3 | Credential of `mile_retention_job` | Environment or `_FILE` (ADR-08 §1) | Read everything; delete evidence and accounts under a declared run; write erasure-log entries. |
| K4 | Credential of `mile_backup_job` | Environment or `_FILE` | Read every table and sequence, including the erasure log and password hashes. |
| K5 | Master key | Environment or `_FILE` for `serve` | Decrypts stored integration secrets and unwraps the notebook key. Its loss makes both unrecoverable (ADR-08 consequences). |
| K6 | Backup private key | Offline, with a spare master key and apart from the backups (ADR-08 §5) | Decrypts every backup. Without the master key, notebooks and stored secrets inside stay encrypted. |
| K7 | Backup public key | With the server | Integrity only: whoever replaces it chooses who can read future backups. |
| K8 | Setup secret | `MILE_SETUP_SECRET` or `_FILE`, given by the operator | First-run takeover before setup completes. Useless afterwards. |
| K9 | Metrics token | Environment or `_FILE` | Read access to `/metrics`. |
| K10 | Mail, Slack and IdP secrets | `settings.secret`, AES-256-GCM under a key derived from K5 (ADR-08 §2) | Access to those services as MILE. |
| K11 | Password hashes; session, invitation and reset token hashes | Database (plan D4, DEC65) | Offline password guessing; no working session or link (ADR-08 consequences). |
| K12 | Enterprise licence signing key | Offline, held by the vendor (`SECURITY.md` §8) | Forged licences. Enterprise only; listed for completeness. |

### 3.3 Integrity properties

These are the promises an attacker would most want to break.

| Code | Property | Source |
| --- | --- | --- |
| I1 | The ledger is append-only for ordinary operations. Only the retention role deletes evidence, and it may update only author links. | Plan 4.2, 4.4; ADR-02 §4.2 |
| I2 | Every event time and duration comes from the database clock, and never runs backwards within a task. | Plan 3.6, 5.1 |
| I3 | No task change without its event; every task version has one. | Plan 5.1; ADR-07 §12 |
| I4 | Published workflow versions and reason code sets never change; an event keeps the version it was made under. | ADR-07 §2; ADR-04 §3 |
| I5 | The reason list follows who moved the card; an intern never settles their own reason or approves their own block. | DEC10, DEC28, DEC69 |
| I6 | The erasure log is complete (written by the database on every delete of evidence or of an account) and never changes. | DEC60; ADR-08 §7 |
| I7 | The settings change log is complete, written by the database, and holds no secret. | DEC22; ADR-08 §4 |
| I8 | Retention is finite and cannot be switched off. | DEC22, DEC62, O64 |
| I9 | The database schema matches the binary that serves it. | Phase 2 design (`schema_migrations`) |

### 3.4 Availability

The database and its backups, and the master key, whose loss destroys encrypted settings and notebooks for good (ADR-08 consequences). Administrator recovery and data export must survive an identity-provider outage (DEC23) and, in Enterprise, licence expiry (DEC43).

## 4. Actors

| Actor | Assumed capability | Likely goal |
| --- | --- | --- |
| Anonymous network attacker | Reaches the reverse proxy; no account | Sign in as someone; read evidence; disrupt service |
| Intern | Signed in; one or more memberships | Read another intern's evidence; excuse their own backward moves; hide or alter their history |
| Mentor | Signed in; mentor of named memberships | Read interns outside their memberships; read private notebooks of others; rewrite evidence |
| HR or department administrator | Signed in; department scope (DEC68) | Exceed scope; erase or alter records outside the process |
| System administrator | Signed in; no evidence access (DEC68) | Read evidence; change settings to switch off protections |
| Malicious or compromised extension | Code linked into the binary through the bridge | Anything the process can do |
| Thief of a server or disk | Offline copy of the host and database files | Read personal data, secrets, keys |
| Thief of a backup | The backup folder or a copy of it | Read personal data; plant a backup |
| Network attacker between `serve` and PostgreSQL | Can read or change traffic on that path | Steal credentials; read or alter data in transit |
| Compromised CI, dependency or base image | Code in the build | Ship a backdoor in a release |
| Operator mistake | Legitimate access, wrong action | Run `serve` as a privileged role; lose a key; expose a port; restore an old backup without reconciliation |

The customer's DBA is trusted (section 1.4).

## 5. Threats by boundary

Asset codes refer to section 3. "P*n*" is a plan phase.

### 5.1 TB1: browser, reverse proxy and `serve`

| ID | STRIDE | Threat | Assets | Mitigation (where) | Status | Residual risk |
| --- | --- | --- | --- | --- | --- | --- |
| T1 | S | Password guessing and credential stuffing | C3, K11 | Argon2id; at most 10 wrong passwords in 15 minutes for one account from one address, 50 from one address, 100 for one account; the same answer and the same work for an unknown account (App) | Tested | Rate limits are in memory (plan Phase 3), so they reset on restart and are per process. |
| T2 | S | Stolen or fixed session | C1 to C3 | Server-side sessions, with random tokens stored as hashes, in secure cookies. The `sessions` table lists the open sessions, and every request looks its token up there, so a token stops working as soon as its session is deleted: on sign-out, a new sign-in from the same browser, a new password or deactivation. It also stops at its end time, 12 hours after sign-in by default, which use never extends. No list of revoked tokens is needed, and no signing secret exists to steal or rotate (App, DB; DEC65, ADR-08 §1) | Tested | A cookie stolen from an open session works until that session ends. `Strict-Transport-Security` is sent only when the request reaches `serve` over TLS (`internal/api`); behind a TLS-terminating proxy the proxy must send it (TM-12). |
| T3 | S | Takeover of a fresh installation before setup | All | The first account needs the operator's setup secret, and is refused when none is set; it is created in one transaction that can succeed once (App, DB) | Tested | Operator must protect the setup secret (`SECURITY.md` §7). 10 wrong guesses in 15 minutes from one address; the secret has at least 32 characters. |
| T4 | S | Account takeover through OIDC linking | C3 | One provider; link by verified email; local administrator login always remains; no IdP tokens kept (DEC23, DEC59) | Planned (P3) | MILE trusts the provider's email verification. |
| T5 | T | Cross-site request forgery; clickjacking | C1 | Every request that changes something is refused when the browser says it came from another site (`Sec-Fetch-Site`, `Origin`), and bodies must be JSON. `X-Frame-Options: DENY`, CSP `frame-ancestors 'none'`. The session cookie is `HttpOnly`, `SameSite=Lax` and, in production, `Secure` with the `__Host-` prefix (App) | Tested | |
| T6 | T, I | Script injection through typed text (task text, comments, notes; Arabic or mixed) | C1, C3 | CSP `default-src 'self'` on every response (App, tested). Interface output handling arrives with the interface (P4) | CSP tested; UI planned (P4) | Depends on the interface never rendering typed text as markup. |
| T7 | T | Client sends its own event time, reason list, column or version | I2, I3, I5 | Database clock overwrites times; database picks the reason list from the mover; version checked (DB, App; `db/SCHEMA.md`) | Schema-tested; `409` path planned (P4) | None known for the database part. |
| T8 | R | A person denies a move, confirmation or setting change | C1, C5 | Every event names its actor; settings change log written by the database; audit log of defined actions (DB; DEC57, DEC71) | Schema-tested | The actor is asserted by the application; the database trusts it (section 6.1). |
| T9 | I | Intern reads another intern's records; mentor reads outside their memberships; system administrator reads evidence | C1, C2 | Authorisation at service and query boundaries, including exports and live updates; `409` returns the task only as the caller may see it (App; DEC68, plan 5.1, Phase 3 permissions matrix) | Planned (P3, P4) | The database knows only who a task's own intern is (`db/SCHEMA.md` "What stays with the application"). |
| T10 | I | Private notebook appears in search, export or review output | C1 | Hidden in the application; encrypted; administrator override off by default and audited (DEC15, DEC16, DEC42) | Planned (P6) | Not hidden from whoever holds the database and the master key (DEC75). |
| T11 | I | Error responses or logs reveal internals or secrets | K1 to K10 | Problem documents without panic contents; access logs carry bounded fields only (App) | Tested | |
| T12 | I | Links users add leak the page through the referrer, or make the server fetch a URL | C1 | `Referrer-Policy: no-referrer` (tested); the server never fetches a link (plan 4.1) | Header tested; rule designed | |
| T13 | I | Wrong client IP recorded on sessions and sign-in audit behind a proxy | C3 | `X-Forwarded-For` counts only when the connection comes from an address in `MILE_TRUSTED_PROXIES`, read from the end (App, Config). `/metrics` ignores forwarding headers. | Tested | The operator must list the proxies, and let only them reach MILE. |
| T14 | I | Formula injection in CSV exports | C1 | Exports protected against formula injection; streamed, not stored (plan Phase 6) | Planned (P6) | |
| T15 | D | Slow or oversized requests | Availability | Read, header, write and idle timeouts; 1 MiB body limit; 1 MiB header limit (Config, App) | Tested | Volume attacks are out of scope (`SECURITY.md` §9). |
| T16 | E | Intern settles their own reason, approves their own block, is their own mentor, closes or rescopes their task | I5 | Triggers (DB; `db/SCHEMA.md`) | Schema-tested | |
| T17 | E | Role escalation through role assignment | C1 to C3 | Assignment rules; no one changes their own roles, and the last administrator stays (`docs/permissions.md` rule 9); `account.role_change` audited (App, DB; plan Phase 3) | Rule 9 schema-tested; who may invite whom with which role tested; changing roles planned (P3) | |
| T63 | S | Someone else uses an invitation or a reset link | C3 | 32 random bytes, stored as a hash, used once, replaced by a new link, ended by deactivation. An invitation lasts 7 days and is refused for anyone who has already joined; a reset link lasts 24 hours, ends with a password change, and nobody can make one for themselves; the secret follows a `#`, so no server or proxy logs it (App, DB) | Tested | The link is only as private as the channel it is sent through, and the administrator who makes it can read it. Whoever uses it first owns the account; the invited person then finds that their link does not work and can report it. |
| T18 | E | Administrator switches off retention, the settings change log or an intern's view of their evidence | I7, I8 | Protected settings cannot be switched off (DEC22); retention limited to 1 to 120 months by the database (`setting_limits`) | Limits schema-tested; settings framework planned (P3) | |
| T19 | T | Administrator moves a cohort's dates or a membership's leaving date to cause early erasure | C1, C2, I8 | Cohort at most five years; membership cannot end after its cohort (DB; O64). `membership.change` is audited. Legal hold (P7) | Partly schema-tested | Changing a cohort's dates is not built yet; it will be audited as `cohort.change` (TM-11). |
| T62 | I | An intern learns a time limit from a response, a `409` or `428`, a live update, a notification, an export or the timing of a reminder | C1 | Limits are stored apart from the task, need their own permission, and never change the task version; reminders go to mentors only (App, DB; ADR-09 §7 to §9) | Designed (P5) | An intern can guess a limit from which tasks were questioned. |

### 5.2 TB2: `serve` and PostgreSQL

| ID | STRIDE | Threat | Assets | Mitigation (where) | Status | Residual risk |
| --- | --- | --- | --- | --- | --- | --- |
| T20 | S, E | `serve` runs as a privileged role by mistake, or a swapped secret file points it at one | I1, I6 | `serve` asks the database who it is (the URL's user name is not trusted) and refuses a superuser, the database owner or a member of it, a table owner, a member of `mile_retention` or `mile_backup`, or a role outside `mile_runtime` (App; plan 4.6) | Tested | |
| T21 | T, I | Traffic between `serve` and PostgreSQL is read or changed; the password is captured | K2, C1 to C5 | In production, `serve` and `migrate` refuse a connection that does not verify the server as `sslmode=verify-full` does, before they send a password. A database on the same machine is exempt (App; `CheckVerifiedTLS`). | Tested | An administrator can accept the risk with `MILE_DATABASE_ALLOW_INSECURE=true`; each start then logs a warning. Outside production nothing is checked. |
| T22 | T | SQL injection | All | SQLc-generated, parameterised queries (ADR-01 §2.1; plan 8). If it happens, the role limits what it can do: no DDL, no history rewrite, no erasure-log read (DB) | sqlc in use; role limits schema-tested | Injection as `mile_app` could still read most data and insert false events. |
| T23 | T | A bug or a compromised application connection rewrites or deletes history | I1, I3, I4 | Append-only triggers on 20 event tables; column grants; no `TRUNCATE` on any table; no `CREATE` or `TEMP`; owns nothing (DB; migration 0007) | Schema-tested | Appending false events remains possible for whoever controls `mile_app`. |
| T24 | T | Application writes a settings change without its log entry, or forges one | I7 | The log is written by a trigger with the owner's rights; `mile_app` has no `INSERT` on it (DB; migration 0006) | Schema-tested | |
| T25 | I | Personal content enters job payloads | C4 | Payload shape check: numbers, booleans and short lowercase tokens only (DB; DEC64) | Schema-tested | The outbox content limits for messages are Phase 5 (DEC70). |
| T26 | R | Application forges or suppresses audit entries | C4 | Entries cannot be changed or deleted except by retention (DB). Defined actions only (foreign key) | Schema-tested | `mile_app` writes audit entries, so their content is only as trustworthy as the server. |
| T27 | I | Application reads the erasure log | C5 | No grant (DB) | Schema-tested | `mile_app` reads everything else, including password hashes and encrypted secrets, as it must. |
| T28 | I | Database URL with its password appears in an error or log | K1, K2 | Configuration errors name the setting, never the value; pool errors never repeat the URL; `_FILE` form (Config, App) | Tested | |
| T29 | D | Requests exhaust the pool; long queries or lock waits stall the server | Availability | Configurable pool maximum, 2 to 100, provisional default 10 (Config). The `428` handshake holds no transaction while a person chooses (ADR-03 §2). Deadlock and serialization retries are bounded (App). PostgreSQL ends a statement of `serve` after 30 seconds, a lock wait after 5 and an idle transaction after 60. | Tested; sizing Phase 8 (TM-3) | The values are starting points, reviewed in Phase 8. An administrator can change them in the URL. |
| T30 | D | Queue tables bloat | Availability | Prompt deletion of finished rows; autovacuum settings (ADR-05 consequences) | Planned (P5) | |
| T31 | E | `mile_app` is made a member of `mile_retention`, which switches off the append-only guard for it | I1 | The guard checks that membership; `roles.sql` warns; `serve` refuses it (DB, App) | Schema-tested; refusal tested | |
| T32 | E | The `serve` process holds credentials beyond `mile_app`: retention runs and scheduled backups run inside it (ADR-05 §4; plan 4.5), and plan Phase 8 sizes "the retention role's pool" | I1, I6, C1 to C5 | Role separation is per connection. A flaw reached through a request runs as `mile_app`. Code execution in the process reaches every credential and key it holds, including K5. | Open (TM-4) | |

### 5.3 TB3: operator CLI and PostgreSQL

| ID | STRIDE | Threat | Assets | Mitigation (where) | Status | Residual risk |
| --- | --- | --- | --- | --- | --- | --- |
| T33 | T | A migration file changed after it was applied; a binary older than the database | I9 | `schema_migrations` records each migration's SHA-256. `migrate` and `serve` refuse a changed file, a gap, or a version the binary does not know; `serve` also refuses an older schema (App) | Tested | Checksums detect drift between binary and database. They do not prove the binary is genuine; that is release signing (T55). |
| T34 | T | Two migrations run at once | I9 | Session-level advisory lock; history read only after the lock is taken (App) | Tested | |
| T35 | T | A migration half-applies | All | Each migration and its history row commit in one transaction (App) | Tested | |
| T36 | T | Migration history edited | I9 | Rows can never be updated or deleted, by the owner either (DB trigger) | Schema-tested | The owner can disable the trigger (DEC72). |
| T37 | T | Development rollback files run against production | All | Only `.up.sql` files are embedded; a release never runs a down file (App) | Tested | |
| T38 | E | `migrate` run as a superuser or a non-owner, leaving objects owned by the wrong role | I1 | `migrate` refuses a superuser (session or current user) and any role that is not the database owner (App) | Tested | |
| T39 | E | The `mile_migrator` credential is kept where `serve` runs, or leaks | I1, I6, I7 | `serve` reads only `MILE_DATABASE_URL`; `migrate` reads `MILE_DATABASE_MIGRATOR_URL` (Config). Where the operator keeps K1 is not documented yet. | Open (TM-13) | Whoever holds K1 can change anything undetected (DEC72). |
| T40 | I | The `mile_backup_job` credential leaks | C1 to C5 | Read-only role (DB; O66) | Grants schema-tested; command planned (P7) | It reads every row, including password hashes and the erasure log. |

### 5.4 TB4: backup folder and keys

| ID | STRIDE | Threat | Assets | Mitigation (where) | Status | Residual risk |
| --- | --- | --- | --- | --- | --- | --- |
| T41 | I | A backup is stolen | C1 to C5 | Encrypted to an X25519 public key (`age`); the private key is offline; the server cannot read its own backups (App; ADR-08 §5, O61). Lifetime 30 days by default, with pruning (DEC33) | Designed (P7) | Copies outside the software's folder are not pruned (data-handling §12). |
| T42 | I | The server or its disk is stolen | C1 to C5, K2 to K5 | Token hashes give no working session (DEC65). Integration secrets and notebooks are encrypted under K5 (ADR-08 §2). Everything else relies on the operator's disk or database encryption (data-handling §6) | Designed | K5 normally lives on the same host, so a stolen host usually yields it too. |
| T43 | T | Restoring an older backup brings back erased records, old sessions or waiting messages | C1 to C4 | Before access reopens: replay the whole erasure log (O65), revoke every session and unused link, cancel waiting messages, re-plan scheduled work, set connection rights again (App; plan 4.5, DEC65) | Designed (P7) | Erasures after the newest saved log copy are lost with the server; the operator keeps their own record of erasure requests (data-handling §12). |
| T44 | T | The erasure-log copy in the backup folder is edited: an added entry makes a restore delete a live record; a removed entry lets erased data return | I6 | JSON lines with a SHA-256 checksum file beside it (ADR-02 §4.4, ADR-08 §7). The checksum detects accidental damage, not a deliberate edit by someone who can write the folder. | Open (TM-5) | |
| T45 | S, T | A planted backup: anyone who has the public key can produce a file that decrypts correctly | C1 to C5 | Encryption to a public key gives confidentiality, not proof of origin. How `restore` and `verify-backup` establish where a file came from is not decided. | Open (TM-6) | |
| T46 | D | The master key or the backup private key is lost | Availability, K5, K6 | Install guide says so plainly; keep a spare master key with the backup private key, apart from the backups; more than one backup copy (ADR-08 consequences; DEC33) | Designed; guide planned (P8) | Loss of K5 is permanent loss of notebooks and stored secrets. |

### 5.5 TB5: monitoring and logs

| ID | STRIDE | Threat | Assets | Mitigation (where) | Status | Residual risk |
| --- | --- | --- | --- | --- | --- | --- |
| T47 | I | `/metrics` read by an unauthorised party | Operational data | Bearer token of at least 32 characters required in production and on any non-loopback listener; constant-time comparison; without a token only loopback peers are served, judged by the socket address and never by forwarding headers (Config, App) | Tested | In development mode on loopback, a reverse proxy on the same host that forwards `/metrics` would expose it, because the proxy's address is loopback. Production mode always requires the token. |
| T48 | I | Metric labels or logs carry personal data | C1 to C3 | Labels limited to route patterns, methods and status codes; logs carry record identifiers only (App; DEC64, plan 6.3) | Tested for HTTP; database metrics built (P2) | Every later metric and log line must keep to the rule. |
| T49 | T | Log forging through a client-supplied request identifier | C4 | Server-generated request IDs; client header ignored (App) | Tested | |
| T50 | D | Metric series explosion | Availability | Unknown routes recorded as `unmatched`, unknown methods as `OTHER` (App) | Tested | |

### 5.6 TB6: outbound destinations

| ID | STRIDE | Threat | Assets | Mitigation (where) | Status | Residual risk |
| --- | --- | --- | --- | --- | --- | --- |
| T51 | I | Data leaves the installation without the administrator's choice (telemetry, update check, support upload) | All | No outbound connection unless configured (DEC74); no telemetry, update check or support channel (DEC73). CI runs the tests with outbound traffic blocked (CI) | Go tests tested (P1); full suite and interface P7 | |
| T52 | I | Notifications carry evidence to Slack or mail | C1 | The kind of item and a link back only: no other names, no task text, no reasons (DEC70). Payloads hold identifiers only (DB) | Payload shape schema-tested; messages planned (P5) | Slack is a cloud service outside the customer's network (data-handling §5). |
| T53 | I | Stored integration secrets leak through the API, exports, logs or the support bundle | K10 | Never returned after saving; never in exports, logs, the audit log, the settings change log or the support bundle (ADR-08 §4) | Designed; change-log part schema-tested | |
| T54 | T | A message is sent twice after a crash | C4 | At-least-once delivery, documented; idempotent handlers inside the database (ADR-05 §3) | Designed (P5) | Duplicates are possible by design. |

### 5.7 TB7: build, dependencies and releases

| ID | STRIDE | Threat | Assets | Mitigation (where) | Status | Residual risk |
| --- | --- | --- | --- | --- | --- | --- |
| T55 | T | A tampered release file or image | All | Checksums, signatures and a dependency inventory with each release (plan Phase 8) | Planned (P8): signing not set up (`SECURITY.md` §3) | |
| T56 | T | A malicious or vulnerable dependency | All | `govulncheck`, static analysis, dependency licence check, `go.sum` (CI); base images pinned by tag and digest (`deploy/Dockerfile`) | Tested | A new vulnerability between releases; the software has no update check, so customers must follow the advisories (`SECURITY.md` §3). |
| T57 | T | Enterprise code enters the public repository, or this module comes to depend on it | Edition boundary | `make boundary-check`; out-of-module build test (CI; ADR-06) | Tested | |
| T58 | I | Business, legal or personal notes published with the repository history | — | Clean-history review before the repository is made public (plan Phase 8, DEC34) | Planned (P8) | |

### 5.8 TB8: the extension bridge

| ID | STRIDE | Threat | Assets | Mitigation (where) | Status | Residual risk |
| --- | --- | --- | --- | --- | --- | --- |
| T59 | E | An extension route shadows a core route such as `/healthz` | Availability, I1 | Extension routes register first; a conflict is a start-up error, not a panic (App; ADR-06 §4) | Tested | |
| T60 | E | An Enterprise migration changes Community tables or triggers | I1, I6 | Separate migration history (ADR-06 §5, plan 6.4). Every Enterprise table follows plan 6.6 and declares its inventory row through the bridge | Designed (P2 registration point, P9) | Enterprise migrations run as the owner, so they are trusted code. Customers can inspect it under NDA (DEC37). |
| T61 | E | Code registered through the bridge runs with the process's rights, including K2, K5 and any other credential the process holds | All | ADR-06 describes the bridge for the Enterprise edition only. This model treats bridge code as fully trusted. | Designed | A binary built with any other bridge is outside this model. |

## 6. Phase 2 in detail

### 6.1 The four roles

`db/roles.sql` creates three group roles and four login roles; a customer admin with `CREATEROLE` and `CREATEDB` runs it once. Nothing needs superuser rights (plan 4.6). Only the three groups may connect; `PUBLIC` loses every database and schema right, including `TEMP` and `CREATE`.

| Login role (group) | Used by | Can | Cannot |
| --- | --- | --- | --- |
| `mile_migrator` (owner) | `migrate`; `restore` (P7) | Everything on the schema, including disabling triggers | Nothing is withheld from an owner (DEC72). `migrate` refuses to run as anyone else, or as a superuser. |
| `mile_app` (`mile_runtime`) | `serve` | Read every table except the erasure log; insert into the listed tables; update named columns of non-ledger tables; delete only checkpoints, jobs, outbox rows and idempotency keys | Update, delete or truncate any event table; run DDL; create temporary tables; read the erasure log; write the settings change log directly |
| `mile_retention_job` (`mile_retention`) | The retention process (P7) | Read everything; delete evidence, accounts and operational rows; empty author links; insert into the erasure log and the audit log | Delete without a declared run (`mile.erasure_run` and `mile.erasure_cause`); update anything but author links and job state; change the erasure log |
| `mile_backup_job` (`mile_backup`) | `backup` (P7) | Read every table and sequence | Change anything |

Two limits of this separation:

- **The database trusts the application's claim of who acted.** The triggers decide the reason list, settlement and closure rights from `actor_user_id` and the task's own intern, but the application supplies `actor_user_id`. Roles beyond "the task's own intern" are application rules (`db/SCHEMA.md`, ADR-07 consequences).
- **Separation is per connection, not per process** (T32, TM-4).

### 6.2 Append-only and no TRUNCATE

`forbid_change` refuses `UPDATE` and `DELETE` on 20 event tables unless the current role is a member of `mile_retention`; column grants then limit the retention role's updates to author links (migrations 0001 and 0007). `TRUNCATE` skips row triggers, so a statement trigger refuses it on every table, for every role. The erasure log and the migration history refuse every change, the retention role and the owner included, unless the owner disables the trigger (DEC72). The schema tests fail if a new table lacks the no-truncate trigger or its inventory row (`db/SCHEMA.md` "A later migration that adds a table").

### 6.3 Refusing a privileged role at start-up

Before it listens, `serve` connects, asks the database who it is, and refuses the roles listed in T20. It then compares the schema history with the migrations it embeds (I9). `/readyz` checks that a connection can be borrowed and answers. These are built and tested, and were a Phase 2 gate condition ("`serve` refuses a privileged database role").

### 6.4 Migration integrity

See T33 to T38. The migrations are embedded in the binary, so the files that run are the files that were built and tested. The checksum check catches a database migrated by a different build. Authenticity of the binary itself rests on release signing (T55, Phase 8).

### 6.5 Erasure log and restore replay

The database writes an erasure-log entry for every delete of evidence or of an account, in the same transaction, and refuses a delete with no declared run (DEC60). Identifiers are random UUIDs that are never reused (plan 6.6 rule 3), so a restore can replay every entry safely; a time filter could miss an erasure whose transaction was open when the dump was taken (O65). A copy of the log goes to the backup folder at every retention run and every backup (ADR-02 §4.4).

Gaps, listed as open questions: the copy's integrity (TM-5); `mile_retention` holds `INSERT` on `erasure_log` directly, so a leaked K3 can add entries that a later replay would act on (TM-7); which role performs the replay deletes (TM-8); the legal-hold check joins the same triggers in Phase 7 (plan Phase 7).

### 6.6 Time

Triggers set `occurred_at` with `clock_timestamp()`, replacing whatever the client sent. Within one task, a new event never takes a time earlier than the previous one, even if the database server's clock is stepped back (migration 0005). The undo window is read from `settings`, bounded to 0 to 3600 seconds (O64), and checked against the database clock. Closures take the database's time.

Residual: the database host's clock is the reference for everything. A wrong clock produces wrong times and durations that the software cannot detect, and the clamp keeps order within a task only. Keeping that clock right is the operator's duty (TM-14). Rows outside the ledger take defaults the application can override, such as `users.created_at` or `jobs.run_at`; they are not evidence. Sessions and links expire by this clock too. Which clock decides retention expiry and reminders is not stated (TM-9).

### 6.7 Concurrency, idempotency, `409` and `428`

- Every task change raises the version by one (DB). The application's `WHERE version = $expected` turns a stale request into `409` (plan 5.1, `db/SCHEMA.md`).
- An idempotency key is scoped to one user and one task, kept as a hash of the request for 24 hours by default (bounded 1 to 168 hours); a reused key with a different body is refused (App; plan 5.1, migration 0006).
- A backward move without a valid reason gets `428` and commits nothing. The transaction ends before the response, so no lock waits on a person (ADR-03 §2). A reason from an outdated code set gets a fresh `428` (ADR-03 §6).
- A board version switch and a card write take the board lock in the same order; the application retries a deadlock or serialization failure a bounded number of times (`db/SCHEMA.md`; App, tested).

### 6.8 SQL injection

All queries are SQLc-generated and parameterised (ADR-01 §2.1, plan 8). Dynamic SQL in the migrations quotes identifiers and literals with `format('%I')` and `%L`. The migration runner sends only embedded files. If an injection still occurred, it would run as `mile_app` (T22).

### 6.9 Denial of service against the database

The pool's maximum is configurable from 2 to 100, with a provisional default of 10. Its final sizing, the share for workers, the LISTEN connection, the retention pool and the behaviour when no connection is free are Phase 8 work, deferred by the owner on 20 December 2026 (plan Phase 8). Pool metrics (in use, idle, waiting) arrive in Phase 2 so that Phase 8 can size it. Statement, lock and idle-in-transaction limits are set (TM-2).

## 7. Assumptions and known limits

Assumptions:

- The customer terminates TLS in front of `serve`, normally at a reverse proxy, and controls who can reach the server and the database (`SECURITY.md` §7).
- The customer's DBA and the holder of the `mile_migrator` credential are trusted (DEC72).
- The database host's clock is correct.
- Keys are stored apart from the backups (ADR-08 §5, DEC33).
- Code registered through the bridge is trusted (ADR-06).
- Identity providers verify the emails they assert (DEC23).

Known limits, stated in the sources:

- A database owner or superuser can alter records undetected; there is no tamper-evident chain in the first release (DEC72, `SECURITY.md` §6).
- A private notebook is hidden in the application, not from someone holding the database and the master key (DEC75).
- Removing a name is not anonymity (plan 4.2, D10).
- Copies outside the software, such as sent messages, downloaded exports and the operator's own backup copies, are not erased by it (data-handling §12).
- Erased rows stay in PostgreSQL's files, write-ahead logs, replicas and archives until those age out (data-handling §12).
- Erasures after the newest saved copy of the erasure log must be repeated if the server is lost (data-handling §12).
- Database connection rights are not part of a `pg_dump`; a database restored under a new name needs them set again (`db/SCHEMA.md` "Known limits").
- The software records the reason a person chose; it cannot tell whether the reason is true (data-handling §9).
- Delivery to Slack and mail is at least once (ADR-05 §3).

## 8. Open questions and follow-ups

| ID | Question | Threats | Phase |
| --- | --- | --- | --- |
| TM-1 | **Closed: decided by the owner on 26 December 2026 and built.** In production, MILE refuses to start unless the database URL uses `sslmode=verify-full`. Two exceptions: the database is on the same machine (loopback or a Unix socket), or the administrator explicitly accepts the risk with `MILE_DATABASE_ALLOW_INSECURE=true`. | T21 | Done; P8 guide |
| TM-2 | **Closed: decided by the owner on 26 December 2026 and built.** `serve` sets a 30-second statement limit, a 5-second lock wait and a 60-second idle-in-transaction limit as connection parameters. A value in the database URL wins. `migrate` has none. | T29 | Done; values reviewed in P8 |
| TM-3 | Pool sizing, the share for workers and the LISTEN connection, the retention pool, and what a request does when no connection is free. Already decided to be Phase 8 work. | T29 | P8 |
| TM-4 | Retention runs and scheduled backups run inside `serve` (ADR-05 §4, plan 4.5), so the process would hold K3 and K4 beside K2 and K5. Accept that and say so, or run them in a separate process or command? | T32 | P5 to P7 |
| TM-5 | How the erasure-log copy in the backup folder is protected against deliberate change, since its checksum sits beside it. | T44 | P7 |
| TM-6 | How `restore` and `verify-backup` establish that a backup file came from this installation; and how a change of the configured backup public key is noticed. | T45 | P7 |
| TM-7 | Should the erasure log be writable only through the `log_erasure` trigger with the owner's rights, as the settings change log is, instead of a direct `INSERT` grant to `mile_retention`? | T44, 6.5 | P7 |
| TM-8 | How the restore's replay deletes pass the append-only and erasure-log triggers. The role is settled: `mile_migrator` runs `restore` (owner, 26 December 2026; ADR-02 §4.2). | T43 | P7 |
| TM-9 | Which clock decides retention expiry and reminder times. Session and link expiry are settled: the database clock (`0008_identity`). Plan 3.6 names event times, durations, the undo window and review cutoffs. | 6.6 | P5, P7 |
| TM-10 | **Closed: agreed by the owner on 31 December 2026.** The operator lists the reverse proxies in `MILE_TRUSTED_PROXIES`; only their `X-Forwarded-For` header is believed. | T13 | P3 |
| TM-11 | Should a change of a cohort's dates be an audited action? It moves the retention clock; `membership.change` covers memberships only. The action `cohort.change` exists since migration `0009`, and creating a cohort uses it; changing the dates must too. | T19 | P3 or P7 |
| TM-12 | The hardening guide must say that a TLS-terminating proxy sends `Strict-Transport-Security`, since `serve` sends it only on direct TLS. | T2 | P8 |
| TM-13 | Where the `mile_migrator` credential is kept: present only while `migrate` runs, never in the environment of `serve`. The automatic backup before every migration (plan 4.5) also needs the backup credential at that time. | T39 | P8 |
| TM-14 | Time synchronisation of the database host as a stated operator duty. | 6.6 | P8 |
| TM-15 | **Closed: agreed by the owner on 28 December 2026.** The permissions matrix is `docs/permissions.md`, and `internal/authz` is tested against it. T9, T10 and T17 stay planned until the services call it. | T9, T10, T17 | P3 |
| TM-16 | The operator hardening guide (O18), which takes TM-1, TM-12, TM-13 and TM-14 and the operator duties in `SECURITY.md` §7. | All | P8 |

## 9. When to update this document

Update it, in the same change, when any of these happens:

- A new table, role, grant or trigger changes what a database role can do (plan 6.6; `db/SCHEMA.md` checklist).
- A new secret is added to ADR-08 §1.
- A new outbound destination is added (plan 4.1, data-handling §5).
- A new subcommand connects to the database or writes to the backup folder.
- A new registration point is added to the bridge (ADR-06 §5).
- An open question in section 8 is answered.
- A phase gate is recorded in `docs/gates/`, from Phase 3 onward. Phase 3 (sign-in and the permissions matrix), Phase 4 (the board and live updates), Phase 5 (outbound messages), Phase 7 (retention, backup and restore) and Phase 8 (full revision with the hardening guide) change it most.
- A decision changes DEC72, the sovereignty rules of plan 4.1 or the encryption scope of DEC75.
- A security report is accepted or an advisory is published.
