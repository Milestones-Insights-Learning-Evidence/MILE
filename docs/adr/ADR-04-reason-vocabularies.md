# ADR-04: Reason vocabularies, versions, confirmation and undo

- Status: Accepted, 5 December 2026. Section 9 lists what still needs confirming. Extended 29 December 2026 by ADR-09: from Phase 5 a code also says what it is for, and the seeded set gains reasons for an unusual time.
- Decisions: DEC10 to DEC14, DEC28, DEC38, DEC39, DEC41, DEC51 to DEC53, DEC69 (decisions workbook v9)
- Plan: sections 3.2, 3.3, 5.2 and 4.3 (O64); Phases 2, 4 and 6
- Related: ADR-03 (the prompt that asks for a reason), ADR-07 (moves, blocks and undo in the schema), ADR-09 (reasons for an unusual time)

## Context

A reason turns a backward move into evidence. That only works if the words mean the same thing over time, if a person cannot excuse their own work unchecked, and if a slip can be undone without leaving a false record. The original specification used one fixed list of codes for everyone. Plan v4.1 replaces it with configurable lists, versions, a confirmation step and undo. This ADR collects those rules in one place.

## Decision

### 1. One code set, two lists (DEC52)

- Each installation has one reason code set. Each code carries an optional intern label and an optional mentor label: two wordings of the same reason, reported as one reason.
- A code without an intern label is on the mentor list only. Interns choose from the intern labels; mentors and administrators choose from the mentor labels (ADR-03 section 3).
- There is no `OTHER` code and no free-text reason (DEC11, DEC41).

### 2. Seeded codes (DEC41)

Companies edit these; editing creates a new version (section 3).

| Intern label | Mentor label | Flag | Needs confirmation |
| --- | --- | --- | --- |
| I need to research this more | Needs more practice on this skill | `counts` | no |
| I misunderstood the task | Misread the requirements | `counts` | no |
| I missed a detail | Missed details | `counts` | no |
| The requirements changed | Requirements changed | `does_not_count` | yes |
| I'm waiting on someone else | Blocked by a third party | `does_not_count` | yes |
| By mistake | By mistake | `does_not_count` | yes |
| (none: mentor list only) | My brief was unclear | `does_not_count` | no |

### 3. Versions (DEC12, DEC13)

- The code set is versioned. Changing a label, adding or retiring a code, or changing a flag creates a new version. A published version never changes.
- Every reason record stores the code and the version it was chosen from, so a later edit cannot change what an old move meant. Snapshot provenance includes the code-set version (plan section 5.2).
- Retiring a code removes it from new choices only. Records that used it keep it.

### 4. Flags (DEC51)

- Each code has one of `counts`, `does_not_count` or `partly_counts`, and may carry `needs_confirmation`.
- `partly_counts` is a third group, shown beside the other two. It is never turned into a fraction or a weight.
- A backward move whose reason is `does_not_count` is excluded from counted revisions once it is confirmed (DEC38 rule 2). Raw movement counts stay separate from counted revisions, and the review shows what each exclusion changed.

### 5. Confirmation (DEC28, DEC53)

- A reason marked `needs_confirmation` that an intern chose is pending until a mentor confirms or rejects it. A pending move is shown as awaiting confirmation and counted neither way.
- Any mentor of that intern can settle it. A reminder goes out after 2 working days, and a department administrator can settle it after 5. Working days follow the installation's working week (plan section 3.6).
- A rejection requires a reason from the mentor list, which replaces the intern's reason.
- A reason that a mentor or administrator chose is final when chosen. An intern can never settle their own reason, and is never a mentor of their own membership.
- The intern sees the state of each of their reasons, including a rejection and the reason that replaced it.
- A confirmation still pending at a review cutoff is shown as pending in that review. Settling it later creates an amendment to the frozen review, not a silent change (plan section 3.4).
- A reason is settled once. It cannot be settled after its move is undone.

### 6. Undo (DEC14, DEC39)

- The person who made a move can undo it within the undo window: 1 minute by default, adjustable by an administrator, at most one hour (O64).
- Forward and backward moves can both be undone (O63, section 9).
- Only the task's latest change can be undone. Once anything else changes the task, such as a later move, an edit or a block, the earlier move can never be undone, even inside the window. An undo cannot itself be undone.
- An undo is a transition of kind `undo` back to the source column, linked to the move it reverses. Nothing is deleted. HR sees the move as undone, and undone moves are not counted (DEC38 rule 5).
- An undo is refused with `409` if the task has changed since the move. It needs no reason, and it cancels any pending confirmation of that move.
- Confirmation requests and notifications for a move are held until its undo window has closed, so nobody is asked to judge a move that is about to disappear.

### 7. Block approval (DEC69)

- Setting a block needs a free-text note (ADR-07 section 7).
- A block set by an intern counts as excluded time only after a mentor approves it, under the same rules as section 5: any mentor of that intern, a reminder after 2 working days, a department administrator after 5, and pending time counted neither way.
- A block set by a mentor or administrator is approved when set.
- Overlapping exclusion periods are merged, so no time is subtracted twice (DEC38 rule 4).

### 8. Where the rules live

The database enforces the code-set versioning, the list chosen from the mover, settling once, never by that intern, and the undo conditions (`db/SCHEMA.md` lists the mechanism for each). The database does not know roles until Phase 3, so "any mentor of that intern" and "a department administrator after 5 working days" stay in the application and the permissions matrix.

### 9. Undoing a forward move (O63)

Answered by the owner on 5 December 2026: yes. DEC14 and DEC39 speak only of backward moves, but undoing a forward move is the cheapest honest fix for a slip, and both events are kept. The limits in section 6 apply to both directions: the mover only, inside the window, and only while the move is the task's latest change.

## Consequences

- An intern cannot quietly excuse their own work: every excusing reason they choose waits for a mentor.
- Editing the vocabulary never rewrites history, because every record names its version.
- The review can show exactly what was excluded and why, from codes alone, with no free text to erase or misread.
- The confirmation queue is a new piece of work for mentors. Reminders and the administrator fallback keep it from stalling, and Phase 6 measures how long confirmations wait.
