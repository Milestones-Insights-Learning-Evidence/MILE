# ADR-09: Task timing: start time, due date, time limits and the reason for an unusual time

- Status: Accepted, 29 December 2026. Corrected the same day: limits belong to the task, not to an intern (sections 2, 9 and 10); reassigning a card resets the timer and the check for lateness (sections 1, 3, 4, 6, 9 and 10); and exports leave the limits out (sections 7, 9 and 10).
- Answers: the time half of O31 (the time-overrun prompt), and O67 to O69 (section 11)
- Plan: sections 3.2, 3.3, 5.1 and 5.2; Phases 4, 5 and 6
- Related: ADR-03 (the backward-move prompt), ADR-04 (reasons, confirmation and undo), ADR-07 (columns, moves and blocks)

## Context

The ledger records every move with its time, but nothing says which move means "work started", a task has no due date, and nobody is told when a task took an unusual time. Checking only whether a task was finished in time hides the case that matters most:

A ticket should take about four hours and is due in five days. The intern leaves it for four days, then pastes in an AI answer and finishes in ten minutes. It is on time, so the task looks normal.

The original specification asked for a reason only when a task overran three times its time allowance. That misses this case, because the work was too short, not too long. One fixed multiple also cannot suit both a one-hour bug fix and a two-week feature.

## Decision

### 1. The column says when the timer runs

- An administrator can mark a column as a **timed column**. It is an ordinary column with the timer switched on. Time spent in it is work time. The marker carries no numbers.
- Usually "In progress" is timed, and "To do", "Review" and "Done" are not. Otherwise the days a mentor takes to review would count as the intern's work.
- A version can have several timed columns, but they sit next to each other. A terminal column cannot be one.
- The marker is part of the workflow version, so changing it publishes a new version (ADR-07 section 2). It is not retroactive: time spent before the change is not work time.
- A task **starts** at its first move into a timed column under its current assignee. A task created in a timed column starts when it is created, and a card reassigned while it is in one starts again at that moment. An undone move starts nothing.
- With no timed column marked, MILE never asks about time. A due date is still shown.

### 2. The task holds the numbers

| Value | Meaning | Set by | Seen by |
| --- | --- | --- | --- |
| Estimate (the existing time allowance) | How long the work takes, for example four hours. A guide only; nothing is checked against it. | A mentor or administrator; an intern only on a task they created | Everyone who sees the task |
| Due date | The last day to finish | As for the estimate | Everyone who sees the task |
| Minimum | Work time below this is too short | A mentor of the intern, or an administrator | Mentors and administrators |
| Maximum | Work time of this or more is too long | A mentor of the intern, or an administrator | Mentors and administrators |

- All four are optional, and each check runs only when its own value is set. A task with none of the last three is never asked about.
- When both limits are set, the minimum is lower.
- The limits belong to the task, not to the intern. They stay in force when the task is given to another intern.
- A due date reserves nothing. Any number of tasks and interns can share one.
- A task an intern creates starts with no limits. A mentor can add them later.
- Limits can change at any time before the task is closed. Every value is kept in the history. Setting limits does not change the task's version and is not a task edit, so the intern's open board does not go stale and nothing shows them that a limit was added.
- The due date is visible, so a change to it is an ordinary task edit, recorded with who and when (ADR-07 section 10).
- Copying a task to other interns copies its estimate, due date and limits. The CSV import can set them.

### 3. When the time is checked

The check runs when a forward move **finishes work**: the card leaves the timed columns, or jumps over them, to a later column. A backward move, an undo, a remap, a move between two timed columns and closing a task as abandoned are never checked.

| Result | Rule |
| --- | --- |
| Too short | Work time is below the minimum |
| Too long | Work time is at or above the maximum |
| Overdue | The work was finished on a day after the due date |

- A finishing move can have several results. MILE asks **one question** for all of them, and one reason answers it.
- Each result asks at most once per assignment of a task. A question whose move was undone does not count as asked.
- Overdue is judged only on an intern's first finish of the task. An intern who finished on time is not late because a review sent the card back. When the card is given to another intern, that intern's first finish is judged too.
- The intern's finish counts, not the mentor's approval. A card moved to Review on the due date is on time, whenever it is reviewed.
- A card that jumps over the timed columns has no work time, so it is too short when a minimum is set.

### 4. How time is counted

- Work time is the sum of all visits to the timed columns under the current assignee. A short fix after a review is added to the earlier work, so it does not look too short.
- **The minimum** uses all of that time, with nothing removed.
- **The maximum** leaves out days off (the installation's working week) and approved blocks. Overlaps are merged (plan section 5.2).
- **A maximum of whole days is counted in working days:** the working days after the start date, up to and including the finish date. Started on day 1 and finished on day 6, with no day off between them, is 5 days, whatever the hour. For several visits, the days of each visit are added. A day that lies entirely inside an approved block is left out.
- **A shorter maximum is counted in minutes.** Nights count, because MILE stores no working hours. The task form says so and suggests whole days for work that will not finish the same day.
- **The due date** is a calendar day in the installation's time zone. A block does not move it; a mentor can.
- **Reassigning a card resets the timer.** The new intern starts at zero, and the minimum and maximum apply to them in full. The first intern's time stays on their own record. If the new intern finishes quickly because part of the work was already done, MILE asks and they say so (section 6).
- Reassigning keeps the due date and the limits. The reassign form shows them, so the mentor can change them in the same step.
- The minimum is not checked for a card that was already in the column when the timer was switched on, because its earlier time was not measured.

### 5. The move goes through, then MILE waits for the reason

- The finishing move is committed with its measured time, the limits and due date in force, and the result. If a reason is needed, the person who made the move is shown the reason list at once.
- **Until they choose a reason, that person cannot change anything else on any board.** The server refuses the change with 428, returns the open question with its reason list, and commits nothing. The question also opens when they next sign in.
- Three things stay possible: reading, answering, and undoing the move inside its undo window.
- The hold applies only to the person who made the move. An intern's open question never holds a mentor or another intern.
- A mentor or administrator can answer for the intern, from the mentor list. That answer is final and ends the hold.
- An open question reads "no reason yet" in the progress view. The person gets a reminder after 2 working days.
- Undoing the move closes the question but does not remove the record. An undone result is not counted and is shown to the mentor as undone, like any undone move.
- The values stored with the move never change. Editing a limit or a due date later cannot create or remove a result.

**Why the finishing move itself is not held.** A backward move is held with 428 until a reason is chosen, and nothing is committed (ADR-03). Here that would open a loophole: an intern who saw "shorter than expected" could cancel, leave the card for an hour, and finish without a trace. Committing the move first keeps the time. Holding everything after it means the question cannot be ignored.

### 6. Reasons

- MILE never refuses a reason from the person's own list. It records what they choose. The mentor then confirms or rejects the reasons that excuse the intern (ADR-04 section 5).
- Each code says what it is for: a backward move, too short, too long, overdue, or several of these. A person is offered the codes for every result the move had, from their own list (ADR-04 section 1).
- Every code set needs at least one intern reason and one mentor reason for each use.
- Versions and flags follow ADR-04. The reason that replaces a rejected one must be for one of the same results.
- **A time result is never a revision.** It is counted apart from backward moves and never adds to a support suggestion based on counted reasons.

Added to the seeded set. Companies edit them.

| Intern sees | Mentor sees | Used for | Flag | Needs confirmation |
| --- | --- | --- | --- | --- |
| I already knew this | Already had this skill | too short | does not count | yes |
| It was easier than expected | Easier than expected | too short | does not count | yes |
| I used AI or another tool for most of it | Used AI or another tool for most of it | too short | partly counts | no |
| Part of it was already done | Part of it was already done | too short | does not count | yes |
| I skipped part of it | Part of the task was skipped | too short | counts | no |
| I moved the card late | Card was moved late | too short, too long, overdue | does not count | yes |
| It was harder than expected | Harder than expected | too long, overdue | partly counts | no |
| I started late | Started late | too long, overdue | counts | no |
| I was working on other tasks | Working on other tasks | too long, overdue | does not count | yes |
| (mentor list only) | My time limits or due date were wrong | too short, too long, overdue | does not count | no |

"The requirements changed" and "I'm waiting on someone else" are now also offered for work that was too long or overdue.

### 7. Who sees what

| Person | Sees |
| --- | --- |
| Intern | The estimate, the due date, their own start time and time taken, "shorter than expected", "longer than expected" or "overdue", their reason and its state |
| Mentors of that intern, department and HR administrators | The same, with the minimum, the maximum and the time waited before the start |
| System administrator, other interns | Nothing (DEC68) |

- **The numbers are hidden, not the practice.** The board's help text tells interns that a mentor can set time limits on a task. It does not say which tasks have them.
- No response, live update or notification for an intern carries a limit, or shows that one was set or changed. Only the question itself shows that a task had one.
- **Exports leave out the limits and keep the intern's own time.** The minimum and maximum are settings of the task, not data about the intern, so no export carries them: not the CSV and JSON exports, and not the export of everything held about one person. The time the intern took, the result and their reason are about the intern, so exports include them. An export of a task that had limits states: "Time limits set by mentors are not included."

The progress view gains two lists per intern:

- **In progress now:** the task, when it started, the time so far, the due date and the limits.
- **Not started:** the task, how long ago it was assigned, and the due date.

These lists read moves on the board. Opening a card is not recorded, and there is still no "last active" indicator (DEC71).

### 8. Reminders

- **The column's dwell limit** is for cards that are stuck, such as one waiting in Review. It sends a neutral reminder to the intern's mentors and never asks for a reason. This settles what the plan left open for Phase 5.
- **The task's maximum:** when a card in a timed column reaches it, the intern's mentors get a neutral reminder. The intern does not, because the timing of the message would reveal the number. Without this reminder, a task that is never finished would never be noticed.
- A card that reaches both on the same day sends one reminder.
- External messages follow DEC70.

### 9. Schema

Two later migrations, each with the next free number. Migrations 0001 to 0007 do not change.

| Change | Detail | Phase |
| --- | --- | --- |
| workflow_columns.is_timed | boolean NOT NULL DEFAULT false. A check refuses it on a terminal column. check_workflow_version refuses timed columns that are not adjacent. | 4 |
| tasks.due_on | date, optional. task_edits accepts due_date, and check_task_change_recorded requires it when the date changes. The runtime role may update the column. | 4 |
| task_limit_events (new, append-only) | id, seq, task_id, min_minutes, max_minutes, actor_user_id, occurred_at. The limits belong to the task, so the row names no intern. The latest row is in force; a row with both limits empty removes them. A trigger refuses the task's own intern and a closed task. | 5 |
| task_timings (new, append-only) | One row per finishing move of a task with a limit or a due date, keyed by transition_id: subject, work time, whether the minimum was skipped, the minimum, maximum, estimate and due date in force, too short, too long, overdue, reason needed. | 5 |
| open_time_questions (new view) | Timings that need a reason, have none, and whose move was not undone, with the person who made the move. The server reads it to hold that person's changes. | 5 |
| reason_codes.for_backward, for_too_short, for_too_long, for_overdue | Existing codes default to backward moves only. At least one must be true. | 5 |
| A new reason code set version | Copies the current set and adds the codes of section 6, because a published set cannot gain codes. | 5 |
| fill_reason_record, check_reason_code_set, check_reason_confirmation | Accept a reason for a time result, check the code's use, and take the actor from the person who answers. A reason is refused after the move is undone. | 5 |

- The database computes the work time, too short, whether the minimum is skipped and whether a reason is needed, and copies the limits and the due date. It refuses a finishing move that should have a task_timings row and has none.
- The server decides too long and overdue, because the database does no time-zone arithmetic (db/SCHEMA.md). The database refuses overdue without a due date, and ignores it on any finish but the current assignee's first.
- The server applies the hold of section 5. It checks for an open question in the same transaction as the change.
- Both new tables are working evidence, with the triggers, grants and data_inventory rows of plan section 6.6. A timing is about the intern and is erased with their reason records, before the transitions. Limit events are about no person and are erased with the task, so erasing one intern never removes the limits of a card that another intern now has.
- Exports read task_timings without its minimum and maximum columns, and never read task_limit_events.

**Why the limits are not columns on tasks.** Every change to a task raises its version, so setting a limit would turn the intern's next move into a 409 and reveal it. A query that reads the whole task would also be one mistake away from sending the limits to the intern. And task_edits keeps no old values, so nobody could check later whether a result was fair.

### 10. Tests

Calculation, without a database:

- Whole-day and minute limits, exactly at each limit and one step either side.
- A visit over days off, over an approved block, and over both at once. A pending or rejected block is not left out.
- Several visits, and a daylight-saving change during a visit.
- A finish on the due date is on time and one on the next day is overdue, on both sides of midnight in the installation's time zone.

Database, as the runtime role:

- A terminal timed column and separated timed columns are refused.
- An intern cannot set limits on their own task. Setting limits leaves the task version unchanged. Old limits stay in the history.
- A change of due date without its edit record is refused.
- A finishing move with no timing row is refused on a task with a limit or a due date. A task with neither needs none.
- Work below the minimum is too short. A jump over the timed columns is too short. Work at the minimum is not.
- A second finish by the same intern adds the visits, does not ask again about the same result, and is never overdue.
- After one intern finished on time and the card was given to another, the new intern's first finish after the due date is overdue.
- A finish that is both overdue and too short records both, asks one question and takes one reason.
- After a reassignment, only the new intern's time counts, from zero, and both limits apply. The first intern's time stays in the ledger under their name.
- The minimum is skipped for a card that was in the column when the timer was switched on.
- A code for another use, a code from the other list, and a reason where none is needed are refused.
- An intern cannot settle their own time reason. A mentor's answer is final at once and closes the question.
- Undoing a finishing move keeps its timing row, closes the question and refuses a reason. Waiting and finishing again leaves both rows.
- Changing a limit after the move changes no result.
- Limits stay in force after a reassignment.
- Erasing one person removes their timings and logs each row. The limits of a task that was reassigned to someone else stay.

API and browser:

- With an open question, every change by that person is refused with 428 and commits nothing, from a second tab or device too. Reading, answering and undoing still work. Other people's changes still work, on the same card too.
- For an intern, no board, task, move, 409, 428, live-update or notification response contains a limit. Checked against the raw responses, not the screen.
- No export contains a minimum or a maximum. The export of one person contains their time, results and reasons, and states that limits are left out.
- Setting a limit while the intern has the board open causes no 409 and no visible change.
- A reminder about a maximum reaches the mentors and never the intern.

Four steps of the existing TestSchema assume that version 1 is the only seeded code set and need updating with the Phase 5 migration:

- "seeded reason set v1 has 7 codes, 1 mentor-only"
- "an edit creates code set v2"
- "recorded reasons keep their v1 code"
- "after the remap, Done -> Testing is judged in v2"

### 11. Questions answered

Answered by the owner on 29 December 2026.

| ID | Question | Answer |
| --- | --- | --- |
| O67 | Ask for the time reason after the move, or hold the move until a reason is chosen? | After the move. The person can change nothing else until they choose one (section 5). |
| O68 | The seeded time reasons and their flags | Accepted. MILE records whichever reason is chosen (section 6). |
| O69 | Should finishing late also ask for a reason? | Yes, against a due date on each task. An estimate counted from the assignment would make every task given on the same day late together. |

## Examples

| Situation | What happens |
| --- | --- |
| Two interns get the same task, due the same day | Two cards with the same date and limits, made by copying. Each has its own timer. If only one is late, only that intern is asked. |
| Two interns share one piece of work, such as a group project | Still one card each (DEC50). Every move, reason and result belongs to one person, so a shared card could not say who did the work. |
| One intern has several tasks due the same day | Allowed. Each is checked on its own. |
| Sara cannot finish until Ali delivers his part | Sara marks her card as blocked, and the mentor approves it, so the time does not count towards her maximum. If she then misses the due date, she chooses "I'm waiting on someone else" and the mentor confirms it. If the mentor moves the due date first, she is not asked about lateness. |
| Ali's card is given to Sara halfway through | Sara's timer starts at zero. Ali's time stays on his record. If she finishes below the minimum because he had done part of it, she chooses "Part of it was already done" and the mentor confirms it. The mentor can move the due date while reassigning. |
| Finished on the due date, after ten minutes of work, with a minimum of two hours | On time, but too short. MILE asks why. |
| Finished late and too fast | Both are recorded. One question, one reason. |

## Consequences

- The case in the context is caught: ten minutes is below the minimum, although the task was on time.
- Mentors decide task by task. A company that does not want this marks no timed column.
- Mentors gain work: setting dates and limits, and settling more reasons. Copying, the CSV import and optional values keep it small.
- An intern is asked at most one question per finish, and none when the task was on time and inside its limits.

### Known limits

- **MILE times the card, not the person.** An intern who moves the card early and leaves it can still land between the two limits. A maximum close to the real effort narrows this gap. It does not close it.
- **A result is a question, not a finding.** MILE cannot tell how the work was done and never says that someone used AI. What settles it is the review, where the mentor asks the intern to explain the work.
- **A forced answer can be a careless one.** The hold guarantees that a reason is chosen, not that it is true. The mentor's confirmation is the check.
- **An intern can guess a limit** from which tasks were questioned.
- **A maximum below one day counts nights.**
- **Cards for shared work are not linked** in the first release.
