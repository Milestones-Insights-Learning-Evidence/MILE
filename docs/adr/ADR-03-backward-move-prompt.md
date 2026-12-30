# ADR-03: The backward-move prompt (HTTP 428)

- Status: Accepted, 1 November 2026. Rewritten 5 December 2026 for plan v4.1. The first version, which defined three triggers, a fixed six-code taxonomy with an `OTHER` code and fault codes chosen only by mentors, is superseded; the git history keeps it. Amended 29 December 2026: ADR-09 answers the time half of O31.
- Decisions: DEC10, DEC11, DEC14, DEC39, DEC49, DEC80 (decisions workbook v9)
- Plan: sections 3.2, 3.3 and 5.1; Phase 4
- Related: ADR-04 (reason vocabularies, confirmation and undo), ADR-07 (what counts as a move)

## Context

MILE asks for a reason at the moment a card goes backward, because a reason asked for later is usually skipped or invented. The original specification did this with three triggers (a backward move, a task overrunning three times its time allowance, and a third entry into a blocked column within seven days), one fixed list of six codes including a free-text `OTHER`, and a rule that only mentors could pick fault codes.

Plan v4.1 replaces most of that. Blocking is a flag, not a column (DEC49), so the third trigger no longer means what it said. The time-overrun prompt is replaced by ADR-09, and whether the blocked-oscillation prompt exists at all is open (O31). The person who makes the move gives the reason, from a list chosen for them (DEC10). There is no `OTHER` and no free text (DEC11). This ADR keeps what survives, the synchronous handshake, and states it against the new rules.

## Decision

### 1. When the prompt fires

- On every backward move, the first included. A move is backward as ADR-07 section 4 defines it, judged by the column order of the workflow version in force at the time of the move.
- Never on a forward move, a `remap` after a workflow change, an `undo`, a reordering inside a column, a drop into the same column (DEC80), or setting or clearing a block.
- Phase 4 builds this prompt only. A question about an unusual time works differently: the move is committed first and the reason follows (ADR-09, Phase 5). The blocked-oscillation prompt is not built until O31 is answered. If it is kept, it follows the handshake of this ADR in Phase 5.

### 2. The handshake

1. A move request carries the task version it expects and an idempotency key (plan section 5.1). It may carry a reason code and the code-set version that code was chosen from.
2. The server locks the task, checks that the caller may move this card, and compares versions. A stale version returns `409` with the current task as the caller may see it.
3. If the move is backward and carries no valid reason, the server returns `428 Precondition Required` and commits nothing. The transaction ends before the response is sent, so no lock is held while the person chooses.
4. The `428` body is an RFC 9457 problem document that adds the reason list for this caller (section 3), the current code-set version and the task's current version.
5. The resubmitted request is a new request. Authorisation, the version, the backward test and the reason are all checked again.

### 3. Which list applies, and what makes a reason valid

- If the mover is the task's own intern, the intern list applies. Anyone else who may move the card is a mentor or an administrator, and the mentor list applies (DEC10, ADR-07 section 11).
- A reason is valid when its code exists in the current code-set version, is active in it, and belongs to the mover's list. The database decides the list from who made the move, so a code from the wrong list is refused whatever the client sends.
- A resubmission that names an older code-set version is refused: it gets a new `428` with the current list, and nothing is committed (section 6).
- There is no free-text field. A person who finds no fitting reason picks the nearest one, and a mentor can reject an intern's excusing reason (ADR-04).

### 4. What a successful backward move writes

In one transaction: the task row with its new column and version, the `move` transition, and the reason record holding the code, the code-set version and the mover. If the reason needs confirmation and the mover is the intern, the reason is pending (ADR-04 section 5). Notification intents go to the outbox in the same transaction (ADR-05) and are held until the undo window closes (ADR-04 section 6).

### 5. Responses in telemetry

`409` and `428` are expected answers in normal use, not faults. Metrics, the dashboard and the alert rules keep them apart from other `4xx` responses and from `5xx` (`docs/operations/monitoring.md`).

### 6. A reason from an outdated code set

Confirmed by the owner on 5 December 2026. A reason chosen from a code-set version that is no longer current is refused with a fresh `428`, never accepted under the old version. The person chooses again from the current list. Accepting the old version was rejected: the server would have to remember which version each `428` showed, and the ledger could record a reason the administrator had already withdrawn.

## Consequences

- Every backward move in the ledger carries a reason, with no orphaned moves and no free text to erase or to read as an accusation.
- No row lock or transaction survives a browser dialog, so an abandoned dialog cannot exhaust connections or block other writers.
- The client cannot widen its own choices: the list is fixed by the database from who made the move.
- If O31 keeps the blocked-oscillation prompt, this ADR gains its trigger definition; the handshake does not change.
- `428` has two meanings from Phase 5: this move needs a reason, or an earlier move still does (ADR-09 section 5). The problem type tells the client which.
