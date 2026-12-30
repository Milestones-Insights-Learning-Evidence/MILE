# Data handling and integrity

This document says what MILE stores, where data can go, how long it is kept, how it is erased, and what the software cannot promise. It is written for the IT and security team of an organisation deciding whether to run MILE, and for the people whose data it holds.

> **Draft.** There is no release yet. This document describes the designed behaviour of the Community and Enterprise editions. Where a part is already built, it says so. Before the first release, this document will be revised so that it describes only tested behaviour, and section 11 will list the test behind each promise.

A copy of this document ships inside every release, next to `LICENSE` and `SECURITY.md`, so an installation without internet access has it too. The version in a release describes that release.

## Contents

1. [The promise in short](#1-the-promise-in-short)
2. [Who holds what](#2-who-holds-what)
3. [What the software stores](#3-what-the-software-stores)
4. [What the software never collects](#4-what-the-software-never-collects)
5. [Where data can leave the installation](#5-where-data-can-leave-the-installation)
6. [Encryption and keys](#6-encryption-and-keys)
7. [Retention, erasure and export](#7-retention-erasure-and-export)
8. [Backups and restore](#8-backups-and-restore)
9. [Integrity of the record](#9-integrity-of-the-record)
10. [What the MILE project can see](#10-what-the-mile-project-can-see)
11. [How to check these claims](#11-how-to-check-these-claims)
12. [Limits you should know](#12-limits-you-should-know)
13. [Data inventory](#13-data-inventory)

## 1. The promise in short

You run the software, own the database and hold every key. The MILE project receives nothing.

- You run MILE on your own machines, in both editions. There is no hosted version.
- It makes no outbound connection unless an administrator sets one up. It runs correctly with all outbound traffic blocked, including on an air-gapped network.
- No telemetry, no usage reporting, no update check, and no use of your data to train any model.
- The Enterprise licence is checked offline against a signed file.
- The web interface loads nothing from other websites.
- Backups are encrypted and written to storage you choose. They are never sent to us.
- Records expire after a period you set, and one person's records can be exported or erased on request.
- The movement history is append-only for the application, and every event time comes from the database clock.
- Support is by email. Nothing in the application contacts us.

## 2. Who holds what

| Party | Holds | Does not hold |
| --- | --- | --- |
| You, the organisation running MILE | The database, the backups, the master key and the backup key, the logs, the configuration | |
| The MILE project | The source code and the release files. For Enterprise customers, licence records: company, contact, slots, edition, expiry and installation identifier. Support emails, and anything you choose to attach to them | Any database, backup, key, log or usage figure from your installation |
| Services you connect | Only what your settings send: emails to your mail server, messages to Slack, sign-in requests to your identity provider | Anything else |

You are responsible for lawful use of the data: the legal basis for holding it, the status of each intern, and what mentors may record. MILE supports those duties with export, erasure and retention. This is general information, not legal advice.

Where PostgreSQL runs is your choice. A managed database service works; that provider then holds the data on your behalf.

## 3. What the software stores

Everything MILE records is in one PostgreSQL database. It stores no uploaded files.

| Group | What is stored | Personal data |
| --- | --- | --- |
| Accounts | Display name, work email, a password hash or the identity provider's subject, roles, account state | Yes |
| Sign-in | Sessions with a hashed token, IP address and browser type; invitation and reset links as hashes | Yes |
| Structure | Organisation, department, cohorts with dates and checkpoint days, boards, columns, skill tags and reason codes, versioned where they affect meaning | Group names only |
| Memberships | Which intern is in which cohort, their mentors, join and leave dates | Yes |
| Tasks | Title, description, tags and their history, assignee history, a record of which text fields were edited, an optional external reference, time estimate and due date, plain-text comments and links. From a later release: time limits a mentor sets, and how long a card spent in the columns marked as work, with the result | Yes, including typed text |
| Movement history | Each card move with the database time, who made it and the time spent in the previous column; the reason chosen; confirmations; undo pairs; block periods with their note and approval; scope-change markers; closures of abandoned tasks | Yes |
| Reviews | Rubrics, self-appraisals, mentor assessments, frozen reviews with amendments, the return-offer recommendation, 1-on-1 agendas | Yes |
| Notebooks | Mentor notes per intern, encrypted, with a visibility level | Yes |
| Operations | Settings and their change log, audit log, erasure log, in-app notifications, queued jobs and outgoing messages, idempotency keys, backup records | Identifiers only |
| Secrets | Mail, Slack and identity-provider secrets, encrypted with the master key | No |
| Installation | A random installation identifier, the time zone, the working week | No |

Section 13 lists every table.

## 4. What the software never collects

MILE has no field for anything beyond a name and a work email, and it records no activity other than what people do on the board.

- No date of birth, national ID, gender, nationality, home address, phone number, photo, university, grades or pay.
- No files. Tasks and comments hold text and links only, and the server never opens a link.
- No attendance, working hours, location, screen or keyboard activity, and no "online now" or "last active" indicator. The time shown for a task is how long its card was in a column, not how long a person worked.
- No free-text reasons for backward moves; they are chosen from a list your administrator controls. A block carries a short note instead, because its cause can be anything.
- No automatic score, ranking or leaderboard, and no AI or machine-learning processing.
- No analytics, advertising or tracking cookies. The only cookies keep a user signed in and protect forms.
- No passwords in readable form, and no tokens from the identity provider.
- Nothing about usage, errors or versions is sent to us.

One thing the software cannot police: people can type anything into a task, a comment or a note. Section 12 covers it.

## 5. Where data can leave the installation

By default, nowhere. A fresh installation opens no outbound connection, and it is built to run on an air-gapped network. Each destination below exists only after an administrator configures it.

```mermaid
flowchart LR
    subgraph net["Your network"]
        B["Users' browsers"] --> P["Your reverse proxy (TLS)"]
        P --> S["MILE server"]
        S --> D[("PostgreSQL")]
        S --> F["Backup folder"]
        M["Your monitoring"] -->|"reads metrics with a token"| S
    end
    S -.->|"if configured"| Mail["Your mail server"]
    S -.->|"if configured"| Slack["Slack"]
    S -.->|"if configured"| IdP["Your identity provider"]
    S -.->|"if configured, later release"| S3["Your S3-compatible storage"]
    S -.->|"if configured, later release"| T["Your trace collector"]
    S x--x V["The MILE project: never"]
```

Solid arrows stay inside your network. A dashed arrow exists only after an administrator configures it. With single sign-on, the browser is also redirected to the identity provider.

| Destination | Edition | What is sent | Notes |
| --- | --- | --- | --- |
| Your mail server | Community | Notification and password-reset emails | The kind of item and a link back; no names other than the recipient's, no task text, no reasons |
| Slack | Community | The same notifications, with the same limits | A cloud service outside your network; leave it off on an air-gapped network |
| Identity provider (OIDC) | Community | Sign-in requests | Can run inside your network. The server keeps the provider's subject and the verified email, and no tokens |
| S3-compatible backup storage | Community, later release | Encrypted backup files | Your own endpoint, which can be on-premises |
| Your trace collector | Community, later release | Timing traces of requests and jobs, with no personal content | For you to monitor the application's health. Off until configured |
| SAML provider, audit streaming, connectors | Enterprise | Sign-in requests; audit events; task data for the connected tool | Each will be listed here in detail when it is built |
| The MILE project | Never | Nothing | No telemetry, licence call, update check or usage report |

Inbound traffic is limited to users' browsers and your monitoring system, which reads the metrics endpoint with a token. Metric labels never carry user IDs, task IDs, emails or notes.

The browser loads no fonts, scripts or images from other sites, and a Content-Security-Policy enforces it. Links that users add open without a referrer, and the server never fetches them.

Any new outbound destination will need its own setting and its own row in this table.

## 6. Encryption and keys

MILE encrypts three things itself: stored secrets, notebook notes and backups. Everything else in the database relies on your disk or database encryption.

| Data | Protection | Who holds the key |
| --- | --- | --- |
| Mail, Slack and identity-provider secrets | Encrypted with keys derived from the master key; never returned by the API after saving | You, in the environment or a file |
| Notebook notes | Encrypted with a notebook key that the master key wraps | You |
| Backups | Encrypted with the backup key | You, apart from the backup folder |
| Passwords | Argon2id hash | No key |
| Session, invitation and reset tokens | Stored as hashes | No key |
| Names, emails, tasks, moves, reasons, reviews | Not encrypted by the software | Your disk or database encryption |
| Traffic between browser and server | TLS at your reverse proxy | You |
| Traffic between server and database | TLS with the database server verified; in production MILE refuses anything weaker unless the database is on the same machine or you accept the risk | You |

Losing the master key makes encrypted settings and notebooks unreadable, and no one can recover them. Keep a spare copy with the private backup key, not with the backups.

A private notebook is hidden inside the application. It is not hidden from someone who holds both the database and the master key.

## 7. Retention, erasure and export

Records expire a set time after an intern's membership ends: their leaving date, or the cohort's end date. Retention cannot be switched off, and every period is finite. A cohort must have an end date.

| Data | Kept for |
| --- | --- |
| Working evidence: tasks, comments, moves, reasons, confirmations, block periods, tag and edit history, notebooks, 1-on-1 agendas | 12 months after the membership ends by default; you can set 1 to 120 months |
| Review record: frozen reviews, amendments, assessments, the recommendation | 12 months after the membership ends by default; you can set 1 to 120 months, separately from working evidence |
| Intern account | Until the last of that person's records expires |
| Mentor or administrator account | 12 months after deactivation |
| Audit log | 12 months in Community; configurable in Enterprise |
| Backups | 30 days by default |
| Idempotency keys | 24 hours by default |
| Settings change log | The life of the installation; setting names and non-secret values only |
| Erasure log | The life of the installation; record identifiers and times only |
| Legal-hold records | 12 months after the hold is lifted |
| Sessions | Until sign-out or expiry; rows removed within 24 hours |
| Invitation links; reset links | 7 days; 24 hours |
| In-app notifications | 90 days, or sooner with the record they point to |
| Delivered messages and finished jobs | 7 days; failed ones 30 days |

The two periods let you keep the review record longer than the raw evidence behind it. If you have your own duty to keep records longer, raise either period up to 120 months.

**Expiry.** A retention job runs under its own database role, the only role allowed to delete evidence. It removes records in dependency order (section 13). The database writes each erased record's identifier to the erasure log in the same transaction, and refuses a delete that is not part of a declared erasure run.

**Erasure and export on request.** One person's records can be erased before expiry, or exported in full. An HR administrator starts either one in the application; a system administrator can do the same from the command line. An export is a download that the server does not keep. It includes private notes about the person unless the requester leaves them out. From a later release a mentor can set time limits on a task: an export leaves those limits out and says so, and includes the time the person took, the result and their reason.

**Records written by someone else.** A record belongs to the person it is about. Erasing a mentor removes the mentor's link from the confirmations and assessments they wrote; the records stay with the intern.

**Legal hold.** A hold suspends erasure for named people or cohorts. It outranks both expiry and an erasure request. Placing and lifting a hold are audited.

## 8. Backups and restore

A backup is one encrypted dump of the database, written to a folder the administrator chooses. Beyond it, only the keys, the configuration and an Enterprise licence file need keeping.

- **Commands.** `backup`, `restore` and `verify-backup`. Backups can also run on a schedule inside the server.
- **Lifetime.** 30 days by default. The software prunes older files in its folder, so erased data leaves those backups within that time.
- **Before upgrades.** An automatic backup is taken before every database migration.
- **Storage.** A folder in the first release; S3-compatible storage in a later release.

A restore runs in this order, before anyone can sign in:

1. `restore` decrypts the dump with the backup key. The restored database is fully readable only with the master key as well.
2. The saved erasure log is replayed, so records erased after the dump was taken are erased again.
3. Every session and unused sign-in link is revoked, messages that were waiting in the dump are cancelled, and scheduled work is planned again.
4. Service reopens.

Step 2 needs an erasure log at least as new as the latest erasure. The log inside a dump is only as new as the dump, so a copy of the log is written to the backup folder at every retention run and every backup.

Your part: keep backups off the database server, keep the key apart from them, and keep more than one copy. Apply the backup lifetime to those extra copies too, because the software prunes only its own folder.

## 9. Integrity of the record

The application cannot change or delete a recorded event. Only the retention process can erase one, and it leaves an entry in the erasure log.

- **Append-only.** Permissions and triggers stop the application's database role from updating, deleting or truncating the movement history. The server refuses to start as a database owner or superuser. *The database part is built and tested.*
- **Time.** The database clock sets every event time, duration, undo window and review cutoff. A browser's clock is never trusted.
- **No duplicates.** Every move carries an idempotency key and an expected version. A retry never creates a second event, and a stale request is rejected.
- **No silent changes.** Every change to a task is recorded as an event, and the database refuses a change without one. *Built and tested.*
- **Undo.** An undone move is stored as a linked pair, and both events stay visible. A block set by an intern removes time from cycle time only after a mentor approves it.
- **Versions.** Workflow columns, reason code sets, fairness rules and rubrics are versioned. An event keeps the version it was made under. A published version cannot be changed. *Built and tested for workflows and reason codes.*
- **Frozen reviews.** A published review is fixed at its cutoff. A later correction is an attributed amendment.
- **Change records.** An audit log covers sign-ins, account and role changes, settings, exports, erasures, legal holds, backups and restores. The settings change log is written by the database and cannot be switched off.
- **Releases.** Each release is published with checksums, signatures and a dependency inventory.

What is not guaranteed: someone with owner rights on the database can alter records, and the software will not detect it. The first release has no tamper-evident chain. The software records the reason a person chose; it cannot tell whether the reason is true.

## 10. What the MILE project can see

Nothing, unless you send it. We have no account on your installation, no remote access and no data feed from it.

- **Support by email only.** Support is free in both editions and works by email. The application has no support button, chat or upload, and sends nothing itself.
- **The support bundle.** The `support-bundle` command writes a local file: version, configuration without secrets, migration state, and job and queue statistics. It holds no personal content, and a test checks that. You decide whether to attach it. We delete bundles 90 days after the case closes. Never send us a database dump or an export.
- **Logs.** The server writes logs to its output, and your log system keeps them. They carry record identifiers, never names, emails or typed text. Read a log before sharing it.
- **Enterprise.** We keep licence records: company, contact, slots, edition, expiry and the installation identifier.
- **Code.** The Community code is public. Enterprise customers can inspect the private code under a non-disclosure agreement.
- **Demonstration.** The public demonstration uses invented interns. It is not a customer installation and is outside this document.

## 11. How to check these claims

Each promise has a check you can run yourself and a test in our build.

| Promise | Check it yourself | Our test |
| --- | --- | --- |
| No outbound connection by default | Block all outbound traffic at the firewall and use the product | The test suite runs with outbound traffic blocked |
| The interface loads nothing from other sites | Watch the browser's network panel; read the Content-Security-Policy header | No request goes to a third-party origin |
| Notifications work offline | Read the in-app inbox with outbound traffic blocked | Every notification is readable in the application |
| The history is append-only | Try to update or delete an event as the application's database role | Append-only tests under the real application role |
| The server refuses a privileged database role | Start it as the database owner | Start-up refusal test |
| Erasure works and survives a restore | Erase a test person, restore an older backup, look again | Erased evidence is absent; a restored backup is reconciled before access |
| A backup needs both keys | Try a restore with one key missing | A restore needs both keys and is complete with them |
| Private notebooks stay private | Search and export as HR | A private notebook never appears in search, export or review output |
| The support bundle holds no personal content | Open the file before sending it | Bundle content test |
| The Enterprise licence is offline | Install and renew a licence with no network | A licence is installed and renewed without a network |

## 12. Limits you should know

These are the places where the promise depends on you, or stops.

- **Typed text.** Task text, comments and notes can contain anything, including health or family details. The software cannot inspect them, so your own policy has to cover them.
- **Removing a name is not anonymity.** A rare task, an exact time or a cohort of five can identify someone without a name.
- **Timestamps show when people work.** Every move is timed, so working patterns can be read from the history.
- **Copies outside the software.** Emails and Slack messages already sent, downloaded exports and your own copies of backups are beyond its reach.
- **The database's own storage.** Erased rows stay in PostgreSQL's files until they are vacuumed, and in write-ahead logs, replicas and point-in-time archives until those age out.
- **Whoever holds the keys can read everything.** Anyone holding the database and the master key can read every record, private notebooks included.
- **Other companies' systems.** Slack and a managed database belong to someone else. Connecting them is your decision and your contract.
- **Erasures after the last saved log.** If the server is lost, erasures made after the newest saved copy of the erasure log must be repeated. Keep your own record of erasure requests.
- **Lawful use is yours.** You decide the legal basis, each intern's status and what mentors may record. This document is not legal advice.

## 13. Data inventory

Every table, whose data it holds, and what erasure does to it.

- **About whom** is the person the record is about. Erasing that person deletes the record.
- **Author links** name who did something. Erasing the author empties the link and keeps the record.
- **Erasure step** is the order in which the retention job deletes one membership's records: children before parents, so no row is left pointing at something already gone. Step 1 cancels queued work, step 7 removes the membership, step 8 the account if nothing else keeps it, and a final step copies the erasure log to the backup folder. Steps 2 and 3 belong to notebooks and reviews, which arrive in later releases.
- **Kept** means the table holds configuration or identifiers only and is not erased with a person.

A test (`TestDataInventoryDocument`) compares this table with the `data_inventory` table of the database, so it always matches the release it ships with.

<!-- inventory:start -->
| Table | About whom | Author links (emptied on erasure) | Retention | Erasure step | Note |
| --- | --- | --- | --- | --- | --- |
| `jobs` | Nobody | - | Operational | 1 | cancelled when their record is erased |
| `outbox_messages` | The recipient | - | Operational | 1 | 7 days after delivery, 30 after failure |
| `reason_confirmations` | The intern, through its parent record | `actor_user_id` | Working evidence | 4 | with its reason record |
| `reason_records` | The intern | `actor_user_id` | Working evidence | 4 |  |
| `transition_undos` | The intern, through its parent record | - | Working evidence | 4 | with its transitions |
| `block_approvals` | The intern, through its parent record | `actor_user_id` | Working evidence | 5 | with its block event |
| `block_events` | The intern | `actor_user_id` | Working evidence | 5 |  |
| `scope_changes` | The intern | `actor_user_id` | Working evidence | 5 |  |
| `task_closures` | The intern | `actor_user_id` | Working evidence | 5 |  |
| `transitions` | The intern | `actor_user_id` | Working evidence | 5 |  |
| `task_assignments` | The intern | `actor_user_id` | Working evidence | 6 |  |
| `task_edits` | The intern | `actor_user_id` | Working evidence | 6 | field names only, no old text |
| `task_tag_events` | The intern | `actor_user_id` | Working evidence | 6 | tag history; current tags are the view task_tags |
| `tasks` | The intern | `created_by` | Working evidence | 6 | deleted when no membership still needs it |
| `membership_mentor_events` | The intern | `mentor_user_id`, `actor_user_id` | Working evidence | 7 |  |
| `memberships` | The user | - | Review record | 7 | deleted last, after the review record expires |
| `role_events` | The user | `actor_user_id` | Account | 8 | before the account; the current roles are the view `user_roles` |
| `user_identities` | The user | - | Account | 8 | before the account; the provider's subject, no tokens |
| `users` | The user | - | Account | 8 | erased when no membership or role keeps the account |
| `audit_actions` | Nobody | - | Kept | - | the audited events |
| `audit_events` | Nobody | `actor_user_id` | Operational | - | 12 months |
| `board_version_events` | Nobody | `actor_user_id` | Kept | - |  |
| `boards` | Nobody | - | Kept | - |  |
| `cohort_checkpoints` | Nobody | - | Kept | - |  |
| `cohorts` | Nobody | `created_by` | Kept | - |  |
| `data_inventory` | Nobody | - | Kept | - | this table |
| `departments` | Nobody | - | Kept | - |  |
| `erasure_log` | Nobody | - | Kept | - | identifiers only; copied to the backup folder |
| `idempotency_keys` | The user | - | Operational | - | 24 hours |
| `installation` | Nobody | - | Kept | - | identifier, time zone, working week, key check |
| `organisations` | Nobody | - | Kept | - |  |
| `reason_code_sets` | Nobody | `created_by` | Kept | - | immutable |
| `reason_codes` | Nobody | - | Kept | - | immutable |
| `schema_migrations` | Nobody | - | Kept | - | migration versions, file names and checksums |
| `setting_limits` | Nobody | - | Kept | - | bounds for numeric settings |
| `sessions` | The user | - | Operational | - | hashed token; deleted at sign-out, or within 24 hours of expiry |
| `settings` | Nobody | `updated_by` | Kept | - | secrets encrypted |
| `settings_changes` | Nobody | `actor_user_id` | Kept | - | written by trigger; never holds a secret |
| `sign_in_links` | The user | `issued_by` | Operational | - | hashed token; invitations 7 days, reset links 24 hours; deleted when used |
| `skill_tags` | Nobody | - | Kept | - |  |
| `workflow_column_maps` | Nobody | - | Kept | - | immutable |
| `workflow_columns` | Nobody | - | Kept | - | immutable |
| `workflow_definitions` | Nobody | - | Kept | - |  |
| `workflow_versions` | Nobody | `created_by` | Kept | - | immutable |
<!-- inventory:end -->

Tables for features in later releases follow the same rules and will appear here when they exist: comments and in-app notifications; rubrics, assessments, self-appraisals, frozen reviews, the recommendation, 1-on-1 agendas, notebooks and notes; retention requests, legal holds and backup records.
