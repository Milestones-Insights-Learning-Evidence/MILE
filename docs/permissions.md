# Permissions matrix

- Status: Agreed by the owner, 28 December 2026. Section 7 lists the decisions. Extended 29 December 2026 for task timing (ADR-09) and with PM-7 and PM-8, and 2 January 2027 with PM-9.
- Plan: `docs/IMPLEMENTATION_PLAN.md` v4.1, sections 3.2 to 3.5 and Phase 3
- Decisions: DEC10, DEC22, DEC28, DEC42, DEC50, DEC53, DEC67 to DEC69, DEC81; O70; ADR-09
- The authorisation code (`internal/authz`) and its tests are derived from section 4. A change to who may do what changes this document first.

## 1. How access is decided

1. **The code checks a permission, never a role name.** It asks "may this person settle this reason?", not "is this person a mentor?" (O70).
2. **A role is a named set of permissions.** Community and Enterprise both ship the five roles below. Custom roles are an Enterprise feature of Phase 9.
3. **Every permission has a scope**: whose records it covers. Holding a permission is not enough; the record must be inside the scope.
4. **Anything not granted is refused.** A new permission starts with no role holding it.
5. **Several roles add up**, each with its own scope. The rules in section 5 still win.
6. **Access is read from the database on every request.** Removing a role, replacing a mentor or deactivating an account takes effect on the next request and ends that person's live updates.

A record outside the caller's scope answers `404`, as if it did not exist. A record the caller can see, with an action they may not take, answers `403`.

## 2. The roles

| Role | For | Where it comes from |
| --- | --- | --- |
| Intern | Doing the work and seeing their own evidence | A cohort membership. It is never granted by hand. |
| Mentor | Guiding named interns | Granted. It lets a person be named on a membership; it shows nothing until they are. |
| Department administrator | Running the department: cohorts, boards, tasks | Granted, for one department |
| HR administrator | Reviews, evidence, retention, erasure | Granted, for one department in Enterprise; Community has only one |
| System administrator | Running the installation: accounts, mail, sign-in, backups | Granted, for the installation |

A department or HR administrator makes someone an intern by adding them to a cohort. Adding someone who already holds a role asks for confirmation first (PM-6).

**Interns are counted by membership, not by role.** An Enterprise licence slot is used by each person with at least one active membership (DEC76), and the database refuses a task with no membership behind it. No change to roles, custom ones included, changes the count.

## 3. Scopes

| Mark | Meaning |
| --- | --- |
| own | Records about the caller. For an intern: their own memberships, active or ended. |
| own, if created | The same, but only a task the caller created |
| named | Interns whose membership names the caller as a mentor now. When a membership ends, its last mentors stay in scope. |
| dept | The caller's department |
| all | The whole installation |
| - | Refused |

When a membership ends:

- The intern can still read their own evidence until it is erased, and can change nothing.
- No one can change the tasks any more.
- Its last mentors, or a department administrator after 5 working days, can still settle a reason or block that was waiting. Otherwise a reason given on the last day could never be confirmed.
- Its last mentors or a department administrator can answer an open question about an unusual time (ADR-09 section 5). The intern no longer can.
- Its last mentors can still write the assessment and the recommendation.

After a task is reassigned, the earlier assignee sees the events from their own time on it, and nothing later.

## 4. The matrix

"Phase" is when the permission is built. Rows for Phases 6 and 7 are the current intent, and are confirmed when those phases are designed.

<!-- matrix:start -->
| Permission | What it allows | Phase | Intern | Mentor | Department administrator | HR administrator | System administrator |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `account.read` | See accounts: name, email, roles, state | 3 | own | named | dept | dept | all |
| `account.invite` | Create an account and its invitation link | 3 | - | - | dept | dept | all |
| `account.reset` | Issue a password-reset link, or change the email address | 3 | - | - | dept | dept | all |
| `account.deactivate` | Deactivate an account and end its sessions; rule 8 limits department administrators | 3 | - | - | dept | dept | all |
| `account.reactivate` | Reactivate an account | 3 | - | - | dept | dept | all |
| `role.grant_mentor` | Grant or remove the mentor role | 3 | - | - | dept | dept | - |
| `role.grant_evidence` | Grant or remove the department and HR administrator roles | 3 | - | - | - | dept | - |
| `role.grant_system` | Grant or remove the system administrator role | 3 | - | - | - | - | all |
| `cohort.manage` | Create and edit a cohort, its dates and review days | 3 | - | - | dept | dept | - |
| `membership.manage` | Add an intern to a cohort, end a membership, name its mentors | 3 | - | - | dept | dept | - |
| `settings.system` | Mail, Slack, identity provider, backups, time zone, working week, and the names of the organisation and its department | 3 | - | - | - | - | all |
| `settings.people` | Retention periods, undo window, confirmation days, notebook levels, optional features | 3 | - | - | - | all | - |
| `audit.read` | Read the audit log and the settings change log | 3 | - | - | - | all | all |
| `task.read` | See a task, its comments and its history | 4 | own | named | dept | dept | - |
| `task.create` | Create a task and assign it | 4 | own | named | dept | - | - |
| `task.edit` | Change a task's title and description | 4 | own | named | dept | - | - |
| `task.edit_terms` | Change a task's tags and external reference | 4 | - | named | dept | - | - |
| `task.schedule` | Set a task's estimate and due date | 4 | own, if created | named | dept | - | - |
| `task.reassign` | Give a task to another intern in scope | 4 | - | named | dept | - | - |
| `task.move` | Move or reorder a card, and undo one's own move | 4 | own | named | dept | - | - |
| `task.comment` | Write a comment | 4 | own | named | dept | - | - |
| `task.block` | Block a card with a note, and clear the block | 4 | own | named | dept | - | - |
| `task.mark_scope` | Mark that a task's scope changed | 4 | - | named | dept | - | - |
| `task.close` | Close a task as abandoned, with a note | 4 | - | named | dept | - | - |
| `task.import` | Import tasks from CSV | 4 | - | - | dept | - | - |
| `task.set_limits` | Set the minimum and maximum work time | 5 | - | named | dept | - | - |
| `task.read_limits` | See the minimum, the maximum and the time waited before the start | 5 | - | named | dept | dept | - |
| `task.answer_timing` | Choose the reason for an unusual time: the person who made the move, or a mentor or department administrator for the intern | 5 | own | named | dept | - | - |
| `confirmation.settle` | Confirm or reject an intern's reason or block | 4 | - | named | dept, after 5 working days | - | - |
| `progress.read` | See the progress view | 4 | own | named | dept | dept | - |
| `workflow.publish` | Publish columns and move a board to them; manage skill tags | 4 | - | - | dept | - | - |
| `code_set.publish` | Publish a new version of the reason list and its flags | 4 | - | - | - | all | - |
| `review.read` | Read frozen reviews and amendments | 6 | own | named | dept | dept | - |
| `review.assess` | Write the assessment, the recommendation and amendments | 6 | - | named | - | - | - |
| `review.self_appraise` | Write a self-appraisal | 6 | own | - | - | - | - |
| `rubric.manage` | Define rubrics and their weights | 6 | - | - | - | dept | - |
| `notebook.write` | Keep notebooks about interns | 6 | - | named | - | - | - |
| `notebook.read_shared` | Read notes that their author shared with this reader | 6 | own | - | - | dept | - |
| `notebook.override` | Open a private notebook; off by default and always audited | 6 | - | - | - | dept | - |
| `export.data` | Download evidence as CSV or JSON | 6 | - | - | dept | dept | - |
| `person.export` | Export everything held about one person | 7 | - | - | - | dept | - |
| `person.erase` | Erase one person before expiry | 7 | - | - | - | dept | - |
| `legal_hold.manage` | Place and lift a legal hold | 7 | - | - | - | dept | - |
| `backup.read` | See when backups ran and whether they worked | 7 | - | - | - | - | all |
<!-- matrix:end -->

Everyone signed in can also change their own password and display name, end their own sessions, read their own notifications and see the names of people who acted on records they can read.

A system administrator with access to the server can export or erase a person from the command line (DEC67). The command line acts with the server's rights, not through this matrix. The database records every erasure, and MILE audits both commands.

## 5. Rules no role can change

These hold for the five roles, for any combination of them and for any custom role. They are checks in the code, not permissions, so there is nothing to grant.

1. **About yourself you are only an intern.** Whoever has a membership uses intern rights on records about it, whatever other roles they hold. They never settle their own reason or block, set or see the time limits on a task assigned to them, mark scope or close a task on it, or assess themselves.
2. **No one mentors their own membership.** The database enforces this too.
3. **An intern never sees another intern's records through a membership.** The intern scope is always "own".
4. **An intern can always read their own evidence** (DEC22). No setting or role takes it away. One thing is hidden on purpose: the time limits on a task assigned to them. They see the result, "shorter than expected" for example, but not the number. No export carries it, and both the export and the board's help text say that limits can exist (ADR-09 section 7).
5. **Only the person who made a move can undo it**, inside the undo window.
6. **The person who moves the card decides the reason list** (DEC10). An intern moving their own card gets the intern list.
7. **A role that runs the system cannot also open evidence.** `settings.system`, `role.grant_system` and `backup.read` never share a role with a permission that reads evidence. One person may hold two roles, and that is visible in the account list.
8. **You can only give what you may grant.** An invitation, a reset link, a new email address or a reactivation is allowed only when the caller may grant every role that account holds. Otherwise a system administrator could reset an HR administrator's password, sign in as them and read evidence. Deactivating is held to the same rule for a caller who can grant no administrator role, so a department administrator can deactivate interns and mentors but no administrator (PM-8). No one uses `account.reset` on their own account: changing your own password takes the one you have (PM-9).
9. **No one changes their own roles**, and the last active HR administrator and the last active system administrator cannot be removed or deactivated.
10. **Some things have no permission at all**: deleting or editing history, switching off retention, and clearing the audit log, the settings change log or the erasure log.

For rule 8, the intern role counts as one that whoever holds `membership.manage` may grant.

## 6. Limits, stated plainly

- **Whoever controls the server or the identity provider can become anyone.** A system administrator who sets the identity provider, or who can read the database, can get past this matrix. It limits what people do through MILE, not what an operator can do underneath it (DEC72, DEC75).
- **One person can hold every role.** In a small company the first administrator usually does. MILE shows it and audits it; it does not forbid it.
- **A shared login cannot be detected.** Two interns using one account are one person to MILE.

## 7. Decisions behind the matrix

PM-1 to PM-6 were accepted by the owner on 28 December 2026, PM-7 and PM-8 on 29 December 2026, PM-9 on 2 January 2027.

| ID | Decision | Why |
| --- | --- | --- |
| PM-1 | HR administrators read the board and change nothing on it. Where the plan says "administrators" may act on a card, it means department administrators. The same holds for "administrator" in ADR-09, except that HR also sees the limits. | The people who judge the evidence should not be able to create it. |
| PM-2 | Only an HR administrator can make someone an HR or department administrator. | A system administrator who could grant it could give themselves access to evidence, which DEC68 rules out. |
| PM-3 | The HR administrator edits the reason list and what counts. The department administrator edits the columns. | The list applies to the whole installation and decides what counts in a review. Columns belong to one department. |
| PM-4 | An intern chooses tags when creating their own task, and cannot change them later. | Tags decide which skill a counted reason belongs to. |
| PM-5 | Setup gives the first person all three administrator roles: system administrator with the account, and the two department roles when that person creates the department at the first sign-in. A recovery command on the server can appoint a new HR administrator, and it is audited. | A small company can start with one person, and no one is ever locked out. |
| PM-6 | Adding someone who already holds a role to a cohort asks for confirmation first. | It makes them an intern as well: they count in the licence, and rule 1 applies to them. |
| PM-7 | After a membership ends, its last mentors can still confirm or reject what was waiting and finish the review, as section 3 describes. | A reason given on the last day could otherwise never be confirmed, and the review could not be completed. |
| PM-8 | A department administrator can deactivate interns and mentors, but no administrator. HR and system administrators can still deactivate any account in their scope. | Otherwise a department administrator could lock out the people who judge the evidence. |
| PM-9 | No one makes a password-reset link for their own account. | Whoever finds an administrator's computer unlocked could otherwise take the account over without knowing the password. |

## 8. How it is built and tested

- One package decides access. It takes the caller, the permission and the record, and has no database or HTTP code in it. Services call it before every change.
- Queries that list records take the caller's scope as a condition, so a missing check returns too little, not too much. Exports and live updates use the same queries.
- A test compares the table in section 4 with the code, in both directions, so the document and the program cannot drift apart.
- Tests generated from the table try every permission as every role, inside and outside its scope. Each rule in section 5 has its own test.
- Enterprise adds custom roles as more sets of the same permissions, and a policy can only narrow what a role allows, never widen it.
