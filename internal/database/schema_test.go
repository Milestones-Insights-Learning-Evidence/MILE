package database

import (
	"testing"
)

// The schema tests check the rules in db/SCHEMA.md, as the real roles
// db/roles.sql creates. TestSchema tells one story in one database: each step builds on
// the ones before it, so when a step that must succeed fails, the rest are
// skipped. The helpers are in schema_helpers_test.go.
//
// In the SQL, :'NAME' is an identifier from testIDs, :GENERAL is the
// department's General tag and :CURSET the current reason code set.

var testIDs = map[string]string{
	// A second department, used by TestSchemaScope only.
	"DEP2": "20000000-0000-0000-0000-000000000002", "COH2": "40000000-0000-0000-0000-000000000002",
	"M3": "50000000-0000-0000-0000-000000000003", "TAG2": "65000000-0000-0000-0000-000000000003",
	"ORG":      "10000000-0000-0000-0000-000000000001",
	"DEP":      "20000000-0000-0000-0000-000000000001",
	"UADMIN":   "30000000-0000-0000-0000-000000000001",
	"UMENTOR":  "30000000-0000-0000-0000-000000000002",
	"UMENTOR2": "30000000-0000-0000-0000-000000000003",
	"UINTERN":  "30000000-0000-0000-0000-000000000004",
	"UINTERN2": "30000000-0000-0000-0000-000000000005",
	"COH":      "40000000-0000-0000-0000-000000000001",
	"M1":       "50000000-0000-0000-0000-000000000001",
	"M2":       "50000000-0000-0000-0000-000000000002",
	"WD":       "60000000-0000-0000-0000-000000000001",
	"WV1":      "61000000-0000-0000-0000-000000000001",
	"WV2":      "61000000-0000-0000-0000-000000000002",
	"WV3":      "61000000-0000-0000-0000-000000000003",
	"TODO":     "62000000-0000-0000-0000-000000000001",
	"DOING":    "62000000-0000-0000-0000-000000000002",
	"REVIEW":   "62000000-0000-0000-0000-000000000003",
	"DONE":     "62000000-0000-0000-0000-000000000004",
	"TODO2":    "62000000-0000-0000-0000-000000000011",
	"DOING2":   "62000000-0000-0000-0000-000000000012",
	"TESTING2": "62000000-0000-0000-0000-000000000013",
	"DONE2":    "62000000-0000-0000-0000-000000000014",
	"TODO3":    "62000000-0000-0000-0000-000000000021",
	"DOING3":   "62000000-0000-0000-0000-000000000022",
	"TESTING3": "62000000-0000-0000-0000-000000000023",
	"DONE3":    "62000000-0000-0000-0000-000000000024",
	"K1":       "63000000-0000-0000-0000-000000000001",
	"K2":       "63000000-0000-0000-0000-000000000002",
	"K3":       "63000000-0000-0000-0000-000000000003",
	"K4":       "63000000-0000-0000-0000-000000000004",
	"K5":       "63000000-0000-0000-0000-000000000005",
	"BOARD":    "64000000-0000-0000-0000-000000000001",
	"TAGSQL":   "65000000-0000-0000-0000-000000000002",
	"T1":       "70000000-0000-0000-0000-000000000001",
	"T2":       "70000000-0000-0000-0000-000000000002",
	"T3":       "70000000-0000-0000-0000-000000000003",
	"T4":       "70000000-0000-0000-0000-000000000004",
	"T5":       "70000000-0000-0000-0000-000000000005",
	"RUN":      "80000000-0000-0000-0000-000000000001",
}

// seedSQL creates an organisation with one board, two interns and two mentors.
const seedSQL = `
	BEGIN;
	INSERT INTO installation DEFAULT VALUES;
	INSERT INTO organisations (id, name) VALUES (:'ORG', 'Acme');
	INSERT INTO departments (id, organisation_id, name) VALUES (:'DEP', :'ORG', 'Backend');
	INSERT INTO skill_tags (id, department_id, name) VALUES (:'TAGSQL', :'DEP', 'SQL');
	INSERT INTO users (id, display_name, email) VALUES
	  (:'UADMIN', 'Admin', 'admin@acme.test'), (:'UMENTOR', 'Mona', 'mona@acme.test'),
	  (:'UMENTOR2', 'Omar', 'omar@acme.test'), (:'UINTERN', 'علي', 'ali@acme.test'), (:'UINTERN2', 'Sara', 'sara@acme.test');
	INSERT INTO cohorts (id, department_id, name, starts_on, ends_on, created_by)
	  VALUES (:'COH', :'DEP', 'Backend, Summer 2026', '2026-07-01', '2026-09-30', :'UADMIN');
	INSERT INTO cohort_checkpoints (cohort_id, day_offset) VALUES (:'COH', 30), (:'COH', 60), (:'COH', 90);
	INSERT INTO memberships (id, cohort_id, user_id, joined_on) VALUES
	  (:'M1', :'COH', :'UINTERN', '2026-07-01'), (:'M2', :'COH', :'UINTERN2', '2026-07-01');
	INSERT INTO membership_mentor_events (membership_id, mentor_user_id, action, actor_user_id) VALUES
	  (:'M1', :'UMENTOR', 'add', :'UADMIN'), (:'M2', :'UMENTOR2', 'add', :'UADMIN');
	INSERT INTO workflow_definitions (id, department_id, name) VALUES (:'WD', :'DEP', 'Default');
	INSERT INTO workflow_versions (id, definition_id, version, created_by) VALUES (:'WV1', :'WD', 1, :'UADMIN');
	INSERT INTO workflow_columns (id, version_id, column_key, name, position, is_terminal) VALUES
	  (:'TODO', :'WV1', :'K1', 'To do', 0, false), (:'DOING', :'WV1', :'K2', 'Doing', 1, false),
	  (:'REVIEW', :'WV1', :'K3', 'Review', 2, false), (:'DONE', :'WV1', :'K4', 'Done', 3, true);
	INSERT INTO boards (id, cohort_id, definition_id, workflow_version_id) VALUES (:'BOARD', :'COH', :'WD', :'WV1');
	INSERT INTO board_version_events (board_id, workflow_version_id, actor_user_id) VALUES (:'BOARD', :'WV1', :'UADMIN');
	COMMIT;`

// seedTaskSQL creates task T1 for intern M1 in the To do column.
const seedTaskSQL = `
	BEGIN;
	INSERT INTO tasks (id, board_id, workflow_version_id, column_id, assignee_membership_id, title, rank, created_by)
	  VALUES (:'T1', :'BOARD', :'WV1', :'TODO', :'M1', 'Build the login page', 'm', :'UMENTOR');
	INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T1', :GENERAL, 'add', :'UMENTOR');
	INSERT INTO task_assignments (task_id, membership_id, actor_user_id) VALUES (:'T1', :'M1', :'UMENTOR');
	INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id, occurred_at)
	  VALUES (:'T1', 'enter', :'WV1', :'TODO', :'UMENTOR', '2000-01-01');
	COMMIT;`

func TestSchema(t *testing.T) {
	t.Parallel()
	s := newSchemaTest(t)

	s.section("setup, as the application role", func() {
		s.ok("organisation, department, people, cohort, board", app, seedSQL)
		s.returns("department got the General tag", app, "1", `
			SELECT count(*) FROM skill_tags WHERE department_id = :'DEP' AND name = 'General';`)
		s.returns("seeded reason set v1 has 7 codes, 1 mentor-only", app, "7|1", `
			SELECT count(*) || '|' || count(*) FILTER (WHERE intern_label IS NULL) FROM reason_codes;`)
	})

	s.section("published definitions never change (ADR-07 section 2, DEC13)", func() {
		s.refused("a version without a terminal column is refused", app, "terminal", `
			BEGIN;
			INSERT INTO workflow_versions (id, definition_id, version) VALUES ('61000000-0000-0000-0000-000000000099', :'WD', 99);
			INSERT INTO workflow_columns (version_id, column_key, name, position) VALUES ('61000000-0000-0000-0000-000000000099', gen_random_uuid(), 'Only', 0);
			COMMIT;`)
		s.refused("a published column cannot be renamed", app, "permission denied", `
			UPDATE workflow_columns SET name = 'Doing it' WHERE id = :'DOING';`)
		s.refused("even the owner cannot change a published column", owner, "append-only", `
			UPDATE workflow_columns SET name = 'Doing it' WHERE id = :'DOING';`)
		s.refused("a published workflow version cannot gain a column", app, "cannot gain columns", `
			INSERT INTO workflow_columns (version_id, column_key, name, position) VALUES (:'WV1', gen_random_uuid(), 'Sneaked in', 9);`)
		s.refused("a published reason code set cannot gain a code", app, "cannot gain codes", `
			INSERT INTO reason_codes (set_id, code_key, intern_label, flag, position)
			  SELECT id, gen_random_uuid(), 'Not my fault', 'does_not_count', 50 FROM reason_code_sets;`)
		s.refused("a reason code set must offer both lists", app, "one intern reason and one mentor reason", `
			BEGIN;
			INSERT INTO reason_code_sets (id, version) VALUES ('74000000-0000-0000-0000-000000000050', 50);
			INSERT INTO reason_codes (set_id, code_key, mentor_label, flag, position)
			  VALUES ('74000000-0000-0000-0000-000000000050', gen_random_uuid(), 'Mentors only', 'counts', 0);
			COMMIT;`)
	})

	s.section("people and dates (DEC28, DEC62)", func() {
		s.refused("an intern cannot be their own mentor", app, "own mentor", `
			INSERT INTO membership_mentor_events (membership_id, mentor_user_id, action, actor_user_id) VALUES (:'M1', :'UINTERN', 'add', :'UADMIN');`)
		s.refused("the same mentor cannot be added twice", app, "already a mentor", `
			INSERT INTO membership_mentor_events (membership_id, mentor_user_id, action, actor_user_id) VALUES (:'M1', :'UMENTOR', 'add', :'UADMIN');`)
		s.refused("a membership cannot end after its cohort", app, "after its cohort ends", `
			UPDATE memberships SET left_on = '2099-01-01' WHERE id = :'M2';`)
		s.refused("a cohort cannot run longer than five years", app, "five_years", `
			UPDATE cohorts SET ends_on = '2099-01-01' WHERE id = :'COH';`)
		s.refused("a cohort cannot be shortened past a membership", app, "cannot end before", `
			BEGIN;
			UPDATE memberships SET left_on = '2026-09-20' WHERE id = :'M2';
			UPDATE cohorts SET ends_on = '2026-09-10' WHERE id = :'COH';
			COMMIT;`)
	})

	s.section("task creation", func() {
		s.ok("create a task with tag, assignment and enter event", app, seedTaskSQL)
		s.returns("the database clock replaced the client's time", app, "t", `
			SELECT occurred_at > now() - interval '1 minute' FROM transitions WHERE task_id = :'T1' AND kind = 'enter';`)
		s.refused("a task without a tag is refused at commit", app, "skill tag", `
			BEGIN;
			INSERT INTO tasks (id, board_id, workflow_version_id, column_id, assignee_membership_id, title, rank, created_by)
			  VALUES (:'T3', :'BOARD', :'WV1', :'TODO', :'M1', 'No tag', 'n', :'UMENTOR');
			INSERT INTO task_assignments (task_id, membership_id, actor_user_id) VALUES (:'T3', :'M1', :'UMENTOR');
			INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T3', 'enter', :'WV1', :'TODO', :'UMENTOR');
			COMMIT;`)
		s.refused("a task without its enter event is refused at commit", app, "no matching transition", `
			BEGIN;
			INSERT INTO tasks (id, board_id, workflow_version_id, column_id, assignee_membership_id, title, rank, created_by)
			  VALUES (:'T3', :'BOARD', :'WV1', :'TODO', :'M1', 'No enter', 'n', :'UMENTOR');
			INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T3', :GENERAL, 'add', :'UMENTOR');
			INSERT INTO task_assignments (task_id, membership_id, actor_user_id) VALUES (:'T3', :'M1', :'UMENTOR');
			COMMIT;`)
		s.refused("a task cannot start in a terminal column", app, "non-terminal", `
			INSERT INTO tasks (board_id, workflow_version_id, column_id, assignee_membership_id, title, rank)
			  VALUES (:'BOARD', :'WV1', :'DONE', :'M1', 'Already done', 'z');`)
	})

	s.section("moves, versions and the backward rule (ADR-07 sections 4, 6, 12)", func() {
		s.ok("forward move To do -> Review needs no reason", app, `
			BEGIN;
			UPDATE tasks SET column_id = :'REVIEW', version = version + 1 WHERE id = :'T1' AND version = 1;
			INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T1', 'move', :'WV1', :'REVIEW', :'UINTERN');
			COMMIT;`)
		s.returns("source column and duration came from the database", app, "true|true|false", `
			SELECT (from_column_id = :'TODO')::text || '|' || (time_in_prev_state_ms >= 0)::text || '|' || is_backward::text
			FROM transitions WHERE task_id = :'T1' AND kind = 'move';`)
		s.refused("a stale version is refused", app, "raise its version by exactly 1", `
			UPDATE tasks SET title = 'Stale edit', version = 2 WHERE id = :'T1';`)
		s.refused("an edit that does not raise the version is refused", app, "raise its version by exactly 1", `
			UPDATE tasks SET title = 'No bump' WHERE id = :'T1';`)
		s.ok("reordering inside a column keeps the version", app, `
			UPDATE tasks SET rank = 'p' WHERE id = :'T1';`)
		s.refused("a version raised with no event behind it is refused at commit", app, "has no event", `
			UPDATE tasks SET rank = 'q', version = version + 1 WHERE id = :'T1';`)
		s.refused("a text edit without its edit record is refused", app, "task_edits row", `
			UPDATE tasks SET title = 'Build the sign-in page', version = version + 1 WHERE id = :'T1';`)
		s.refused("an edit record must name the fields that changed", app, "naming exactly", `
			BEGIN;
			UPDATE tasks SET title = 'Build the sign-in page', version = version + 1 WHERE id = :'T1';
			INSERT INTO task_edits (task_id, changed, actor_user_id) VALUES (:'T1', '{description}', :'UINTERN');
			COMMIT;`)
		s.ok("a text edit with its edit record", app, `
			BEGIN;
			UPDATE tasks SET title = 'Build the sign-in page', version = version + 1 WHERE id = :'T1';
			INSERT INTO task_edits (task_id, changed, actor_user_id) VALUES (:'T1', '{title}', :'UINTERN');
			COMMIT;`)
		s.refused("a drop into the same column is not a transition", app, "same column", `
			BEGIN;
			UPDATE tasks SET version = version + 1 WHERE id = :'T1';
			INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T1', 'move', :'WV1', :'REVIEW', :'UINTERN');
			COMMIT;`)
		s.refused("a backward move without a reason is refused at commit (428)", app, "needs a reason", `
			BEGIN;
			UPDATE tasks SET column_id = :'DOING', version = version + 1 WHERE id = :'T1';
			INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T1', 'move', :'WV1', :'DOING', :'UINTERN');
			COMMIT;`)
		s.refused("an intern cannot use a mentor-only code, even by claiming the mentor list", app, "not on the intern list", `
			BEGIN;
			UPDATE tasks SET column_id = :'DOING', version = version + 1 WHERE id = :'T1';
			INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
			  VALUES ('71000000-0000-0000-0000-000000000001', :'T1', 'move', :'WV1', :'DOING', :'UINTERN');
			INSERT INTO reason_records (transition_id, code_set_id, code_id, list_used)
			  VALUES ('71000000-0000-0000-0000-000000000001', :CURSET, (SELECT id FROM reason_codes WHERE set_id = :CURSET AND mentor_label = 'My brief was unclear'), 'mentor');
			COMMIT;`)
		s.ok("backward move by the intern with an excusing reason", app, `
			BEGIN;
			UPDATE tasks SET column_id = :'DOING', version = version + 1 WHERE id = :'T1';
			INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
			  VALUES ('71000000-0000-0000-0000-000000000002', :'T1', 'move', :'WV1', :'DOING', :'UINTERN');
			INSERT INTO reason_records (id, transition_id, code_set_id, code_id, list_used)
			  VALUES ('72000000-0000-0000-0000-000000000002', '71000000-0000-0000-0000-000000000002', :CURSET, (SELECT id FROM reason_codes WHERE set_id = :CURSET AND intern_label = 'By mistake'), 'mentor');
			COMMIT;`)
		s.returns("the database chose the intern list; the reason is pending; subject and actor are right", app, "pending|intern|true|true", `
			SELECT s.status || '|' || r.list_used || '|' || (r.subject_membership_id = :'M1')::text || '|' || (r.actor_user_id = :'UINTERN')::text
			FROM reason_status s JOIN reason_records r ON r.id = s.reason_record_id
			WHERE s.reason_record_id = '72000000-0000-0000-0000-000000000002';`)
	})

	s.section("undo (ADR-07 section 11)", func() {
		s.refused("someone other than the mover cannot undo", app, "only the person who made the move", `
			BEGIN;
			UPDATE tasks SET column_id = :'REVIEW', version = version + 1 WHERE id = :'T1';
			INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
			  VALUES ('71000000-0000-0000-0000-000000000003', :'T1', 'undo', :'WV1', :'REVIEW', :'UMENTOR');
			INSERT INTO transition_undos VALUES ('71000000-0000-0000-0000-000000000002', '71000000-0000-0000-0000-000000000003');
			COMMIT;`)
		s.ok("the mover undoes inside the window", app, `
			BEGIN;
			UPDATE tasks SET column_id = :'REVIEW', version = version + 1 WHERE id = :'T1';
			INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
			  VALUES ('71000000-0000-0000-0000-000000000004', :'T1', 'undo', :'WV1', :'REVIEW', :'UINTERN');
			INSERT INTO transition_undos VALUES ('71000000-0000-0000-0000-000000000002', '71000000-0000-0000-0000-000000000004');
			COMMIT;`)
		s.returns("the undo cancelled the pending confirmation; the undo is not backward", app, "cancelled|false", `
			SELECT s.status || '|' || (SELECT is_backward::text FROM transitions WHERE id = '71000000-0000-0000-0000-000000000004')
			FROM reason_status s WHERE s.reason_record_id = '72000000-0000-0000-0000-000000000002';`)
		s.refused("a cancelled confirmation cannot be settled", app, "undone", `
			INSERT INTO reason_confirmations (reason_record_id, outcome, actor_user_id)
			  VALUES ('72000000-0000-0000-0000-000000000002', 'confirmed', :'UMENTOR');`)
	})

	s.section("confirmation (DEC28, DEC53)", func() {
		s.ok("another backward move with an excusing reason", app, `
			BEGIN;
			UPDATE tasks SET column_id = :'TODO', version = version + 1 WHERE id = :'T1';
			INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
			  VALUES ('71000000-0000-0000-0000-000000000005', :'T1', 'move', :'WV1', :'TODO', :'UINTERN');
			INSERT INTO reason_records (id, transition_id, code_set_id, code_id)
			  VALUES ('72000000-0000-0000-0000-000000000005', '71000000-0000-0000-0000-000000000005', :CURSET, (SELECT id FROM reason_codes WHERE set_id = :CURSET AND intern_label = 'The requirements changed'));
			COMMIT;`)
		s.refused("the undo is refused once the task changed", app, "changed since the move", `
			BEGIN;
			UPDATE tasks SET description = 'Edited meanwhile', version = version + 1 WHERE id = :'T1';
			INSERT INTO task_edits (task_id, changed, actor_user_id) VALUES (:'T1', '{description}', :'UMENTOR');
			UPDATE tasks SET column_id = :'REVIEW', version = version + 1 WHERE id = :'T1';
			INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
			  VALUES ('71000000-0000-0000-0000-000000000006', :'T1', 'undo', :'WV1', :'REVIEW', :'UINTERN');
			INSERT INTO transition_undos VALUES ('71000000-0000-0000-0000-000000000005', '71000000-0000-0000-0000-000000000006');
			COMMIT;`)
		s.refused("an intern cannot settle their own reason", app, "own reason", `
			INSERT INTO reason_confirmations (reason_record_id, outcome, actor_user_id)
			  VALUES ('72000000-0000-0000-0000-000000000005', 'confirmed', :'UINTERN');`)
		s.refused("a rejection needs a mentor-list replacement", app, "mentor list", `
			INSERT INTO reason_confirmations (reason_record_id, outcome, actor_user_id)
			  VALUES ('72000000-0000-0000-0000-000000000005', 'rejected', :'UMENTOR');`)
		s.ok("the mentor rejects it with a mentor-list reason", app, `
			INSERT INTO reason_confirmations (reason_record_id, outcome, replacement_code_set_id, replacement_code_id, actor_user_id)
			  VALUES ('72000000-0000-0000-0000-000000000005', 'rejected', :CURSET, (SELECT id FROM reason_codes WHERE set_id = :CURSET AND mentor_label = 'Misread the requirements'), :'UMENTOR');`)
		s.returns("the intern can see the rejection and the reason that replaced it", app, "rejected|Misread the requirements", `
			SELECT s.status || '|' || c.mentor_label FROM reason_status s JOIN reason_codes c ON c.id = s.effective_code_id
			WHERE s.reason_record_id = '72000000-0000-0000-0000-000000000005';`)
		s.refused("a reason is settled only once", app, "duplicate key", `
			INSERT INTO reason_confirmations (reason_record_id, outcome, actor_user_id)
			  VALUES ('72000000-0000-0000-0000-000000000005', 'confirmed', :'UMENTOR');`)
		s.ok("a mentor's backward move with a mentor reason", app, `
			BEGIN;
			UPDATE tasks SET column_id = :'DONE', version = version + 1 WHERE id = :'T1';
			INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T1', 'move', :'WV1', :'DONE', :'UINTERN');
			UPDATE tasks SET column_id = :'REVIEW', version = version + 1 WHERE id = :'T1';
			INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
			  VALUES ('71000000-0000-0000-0000-000000000007', :'T1', 'move', :'WV1', :'REVIEW', :'UMENTOR');
			INSERT INTO reason_records (id, transition_id, code_set_id, code_id)
			  VALUES ('72000000-0000-0000-0000-000000000007', '71000000-0000-0000-0000-000000000007', :CURSET, (SELECT id FROM reason_codes WHERE set_id = :CURSET AND mentor_label = 'Requirements changed'));
			COMMIT;`)
		s.returns("a move out of the terminal column was backward; the mentor's reason is final", app, "true|mentor|final", `
			SELECT (SELECT is_backward::text FROM transitions WHERE id = '71000000-0000-0000-0000-000000000007') || '|' || list_used || '|' || status
			FROM reason_status WHERE reason_record_id = '72000000-0000-0000-0000-000000000007';`)
		s.refused("a final reason takes no confirmation", app, "final when chosen", `
			INSERT INTO reason_confirmations (reason_record_id, outcome, actor_user_id)
			  VALUES ('72000000-0000-0000-0000-000000000007', 'confirmed', :'UMENTOR');`)
	})

	s.section("undo window", func() {
		s.ok("shorten the undo window to 1 second", app, `
			UPDATE settings SET value = '1', updated_by = :'UADMIN' WHERE key = 'undo.window_seconds';`)
		s.ok("a forward move, then a pause", app, `
			BEGIN;
			UPDATE tasks SET column_id = :'DONE', version = version + 1 WHERE id = :'T1';
			INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
			  VALUES ('71000000-0000-0000-0000-000000000008', :'T1', 'move', :'WV1', :'DONE', :'UINTERN');
			COMMIT;
			SELECT pg_sleep(1.5);`)
		s.refused("an undo after the window is refused", app, "undo window", `
			BEGIN;
			UPDATE tasks SET column_id = :'REVIEW', version = version + 1 WHERE id = :'T1';
			INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
			  VALUES ('71000000-0000-0000-0000-000000000009', :'T1', 'undo', :'WV1', :'REVIEW', :'UINTERN');
			INSERT INTO transition_undos VALUES ('71000000-0000-0000-0000-000000000008', '71000000-0000-0000-0000-000000000009');
			COMMIT;`)
		s.ok("restore the window", app, `
			UPDATE settings SET value = '60', updated_by = :'UADMIN' WHERE key = 'undo.window_seconds';`)
	})

	s.section("blocks, scope changes, closure (ADR-07 sections 7 to 9, DEC69, DEC81)", func() {
		s.ok("second task, created by the intern in Doing", app, `
			BEGIN;
			INSERT INTO tasks (id, board_id, workflow_version_id, column_id, assignee_membership_id, title, rank, created_by)
			  VALUES (:'T2', :'BOARD', :'WV1', :'DOING', :'M1', 'Write tests', 'm', :'UINTERN');
			INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T2', :GENERAL, 'add', :'UINTERN');
			INSERT INTO task_assignments (task_id, membership_id, actor_user_id) VALUES (:'T2', :'M1', :'UINTERN');
			INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T2', 'enter', :'WV1', :'DOING', :'UINTERN');
			COMMIT;`)
		s.refused("a block needs a note", app, "check constraint", `
			BEGIN;
			UPDATE tasks SET is_blocked = true, version = version + 1 WHERE id = :'T2';
			INSERT INTO block_events (task_id, action, actor_user_id) VALUES (:'T2', 'set', :'UINTERN');
			COMMIT;`)
		s.refused("the blocked flag needs its event", app, "blocked flag has no matching", `
			UPDATE tasks SET is_blocked = true, version = version + 1 WHERE id = :'T2';`)
		s.refused("a mentor's block must be approved when it is set", app, "approved when set", `
			BEGIN;
			UPDATE tasks SET is_blocked = true, version = version + 1 WHERE id = :'T2';
			INSERT INTO block_events (task_id, action, note, actor_user_id) VALUES (:'T2', 'set', 'Waiting for a design decision', :'UMENTOR');
			COMMIT;`)
		s.ok("an intern blocks with a note", app, `
			BEGIN;
			UPDATE tasks SET is_blocked = true, version = version + 1 WHERE id = :'T2';
			INSERT INTO block_events (id, task_id, action, note, actor_user_id)
			  VALUES ('73000000-0000-0000-0000-000000000001', :'T2', 'set', 'Waiting for the staging database from IT', :'UINTERN');
			COMMIT;`)
		s.refused("an intern cannot approve a block on their own task", app, "own task", `
			INSERT INTO block_approvals (block_event_id, outcome, actor_user_id) VALUES ('73000000-0000-0000-0000-000000000001', 'approved', :'UINTERN');`)
		s.ok("a mentor approves it", app, `
			INSERT INTO block_approvals (block_event_id, outcome, actor_user_id) VALUES ('73000000-0000-0000-0000-000000000001', 'approved', :'UMENTOR');`)
		s.ok("a blocked card can still move; then the block is cleared", app, `
			BEGIN;
			UPDATE tasks SET column_id = :'REVIEW', version = version + 1 WHERE id = :'T2';
			INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T2', 'move', :'WV1', :'REVIEW', :'UINTERN');
			UPDATE tasks SET is_blocked = false, version = version + 1 WHERE id = :'T2';
			INSERT INTO block_events (task_id, action, actor_user_id) VALUES (:'T2', 'clear', :'UINTERN');
			COMMIT;`)
		s.returns("the block interval is closed and approved", app, "true|approved", `
			SELECT (ended_at IS NOT NULL)::text || '|' || approval FROM block_intervals WHERE block_event_id = '73000000-0000-0000-0000-000000000001';`)
		s.refused("the intern cannot mark a scope change on their own task", app, "only a mentor or administrator", `
			BEGIN;
			UPDATE tasks SET version = version + 1 WHERE id = :'T2';
			INSERT INTO scope_changes (task_id, actor_user_id) VALUES (:'T2', :'UINTERN');
			COMMIT;`)
		s.ok("a mentor marks a scope change with no text edit", app, `
			BEGIN;
			UPDATE tasks SET version = version + 1 WHERE id = :'T2';
			INSERT INTO scope_changes (task_id, actor_user_id) VALUES (:'T2', :'UMENTOR');
			COMMIT;`)
		s.refused("a finished task cannot be abandoned", app, "terminal column", `
			BEGIN;
			UPDATE tasks SET column_id = :'DONE', version = version + 1 WHERE id = :'T2';
			INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T2', 'move', :'WV1', :'DONE', :'UINTERN');
			UPDATE tasks SET closed_at = now(), version = version + 1 WHERE id = :'T2';
			INSERT INTO task_closures (task_id, note, actor_user_id) VALUES (:'T2', 'Dropped', :'UMENTOR');
			COMMIT;`)
		s.refused("the intern cannot abandon their own task", app, "only a mentor or administrator", `
			BEGIN;
			UPDATE tasks SET closed_at = now(), version = version + 1 WHERE id = :'T2';
			INSERT INTO task_closures (task_id, note, actor_user_id) VALUES (:'T2', 'I give up', :'UINTERN');
			COMMIT;`)
		s.ok("a mentor blocks the task (approved when set), then closes it as abandoned", app, `
			BEGIN;
			UPDATE tasks SET is_blocked = true, version = version + 1 WHERE id = :'T2';
			INSERT INTO block_events (id, task_id, action, note, actor_user_id)
			  VALUES ('73000000-0000-0000-0000-000000000002', :'T2', 'set', 'Product team is reconsidering the feature', :'UMENTOR');
			INSERT INTO block_approvals (block_event_id, outcome, actor_user_id) VALUES ('73000000-0000-0000-0000-000000000002', 'approved', :'UMENTOR');
			UPDATE tasks SET closed_at = '2000-01-01', version = version + 1 WHERE id = :'T2';
			INSERT INTO task_closures (task_id, note, actor_user_id) VALUES (:'T2', 'Feature cancelled by the product team', :'UMENTOR');
			COMMIT;`)
		s.returns("the closing time is the database's; the closure ended the open block", app, "true|true", `
			SELECT (closed_at > now() - interval '1 minute')::text || '|' ||
			       (SELECT (ended_at IS NOT NULL)::text FROM block_intervals WHERE block_event_id = '73000000-0000-0000-0000-000000000002')
			FROM tasks WHERE id = :'T2';`)
		s.refused("a closed task cannot change", app, "closed", `
			UPDATE tasks SET title = 'Reopen?', version = version + 1 WHERE id = :'T2';`)
	})

	s.section("skill tags keep their history", func() {
		s.ok("add the SQL tag", app, `
			BEGIN;
			UPDATE tasks SET version = version + 1 WHERE id = :'T1';
			INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T1', :'TAGSQL', 'add', :'UMENTOR');
			COMMIT;`)
		s.refused("the same tag cannot be added twice", app, "already has this tag", `
			INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T1', :'TAGSQL', 'add', :'UMENTOR');`)
		s.ok("remove the General tag", app, `
			BEGIN;
			UPDATE tasks SET version = version + 1 WHERE id = :'T1';
			INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T1', :GENERAL, 'remove', :'UMENTOR');
			COMMIT;`)
		s.returns("current tags are SQL only, and all three tag events are kept", app, "SQL|3", `
			SELECT (SELECT string_agg(g.name, ',') FROM task_tags tt JOIN skill_tags g ON g.id = tt.tag_id WHERE tt.task_id = :'T1')
			       || '|' || (SELECT count(*) FROM task_tag_events WHERE task_id = :'T1');`)
		s.refused("the last tag cannot be removed", app, "at least one skill tag", `
			INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T1', :'TAGSQL', 'remove', :'UMENTOR');`)
		s.refused("a retired tag cannot be added", app, "retired", `
			BEGIN;
			UPDATE skill_tags SET retired_at = now() WHERE name = 'General';
			INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T1', :GENERAL, 'add', :'UMENTOR');
			COMMIT;`)
	})

	s.section("reason code versioning (DEC13)", func() {
		s.ok("an edit creates code set v2", app, `
			BEGIN;
			INSERT INTO reason_code_sets (id, version, created_by) VALUES ('74000000-0000-0000-0000-000000000002', 2, :'UADMIN');
			INSERT INTO reason_codes (set_id, code_key, intern_label, mentor_label, flag, needs_confirmation, position)
			  SELECT '74000000-0000-0000-0000-000000000002', code_key,
			         CASE WHEN intern_label = 'I missed a detail' THEN 'I overlooked something' ELSE intern_label END,
			         mentor_label, flag, needs_confirmation, position
			  FROM reason_codes WHERE set_id = (SELECT id FROM reason_code_sets WHERE version = 1);
			COMMIT;`)
		s.returns("recorded reasons keep their v1 code", app, "1", `
			SELECT DISTINCT s.version FROM reason_records r JOIN reason_code_sets s ON s.id = r.code_set_id;`)
		s.refused("a new reason cannot use an old-version code", app, "current code set", `
			BEGIN;
			UPDATE tasks SET column_id = :'DOING', version = version + 1 WHERE id = :'T1';
			INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
			  VALUES ('71000000-0000-0000-0000-000000000010', :'T1', 'move', :'WV1', :'DOING', :'UINTERN');
			INSERT INTO reason_records (transition_id, code_set_id, code_id)
			  SELECT '71000000-0000-0000-0000-000000000010', set_id, id FROM reason_codes
			  WHERE set_id = (SELECT id FROM reason_code_sets WHERE version = 1) AND intern_label = 'I missed a detail';
			COMMIT;`)
	})

	s.section("moving the board to a new workflow version (DEC78, DEC79)", func() {
		s.ok("v2 drops Review and adds Testing", app, `
			BEGIN;
			INSERT INTO workflow_versions (id, definition_id, version, created_by) VALUES (:'WV2', :'WD', 2, :'UADMIN');
			INSERT INTO workflow_columns (id, version_id, column_key, name, position, is_terminal) VALUES
			  (:'TODO2', :'WV2', :'K1', 'To do', 0, false), (:'DOING2', :'WV2', :'K2', 'In progress', 1, false),
			  (:'TESTING2', :'WV2', :'K5', 'Testing', 2, false), (:'DONE2', :'WV2', :'K4', 'Done', 3, true);
			INSERT INTO workflow_column_maps VALUES
			  (:'WV1', :'TODO', :'WV2', :'TODO2'), (:'WV1', :'DOING', :'WV2', :'DOING2'),
			  (:'WV1', :'REVIEW', :'WV2', :'TESTING2'), (:'WV1', :'DONE', :'WV2', :'DONE2');
			COMMIT;`)
		s.refused("a move cannot skip the remap", app, "remap the task first", `
			BEGIN;
			UPDATE boards SET workflow_version_id = :'WV2' WHERE id = :'BOARD';
			INSERT INTO board_version_events (board_id, workflow_version_id, actor_user_id) VALUES (:'BOARD', :'WV2', :'UADMIN');
			UPDATE tasks SET workflow_version_id = :'WV2', column_id = :'DONE2', version = version + 1 WHERE id = :'T1';
			INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T1', 'move', :'WV2', :'DONE2', :'UINTERN');
			COMMIT;`)
		s.refused("a remap must follow the map", app, "column map", `
			BEGIN;
			UPDATE boards SET workflow_version_id = :'WV2' WHERE id = :'BOARD';
			INSERT INTO board_version_events (board_id, workflow_version_id, actor_user_id) VALUES (:'BOARD', :'WV2', :'UADMIN');
			UPDATE tasks SET workflow_version_id = :'WV2', column_id = :'TODO2', version = version + 1 WHERE id = :'T1';
			INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T1', 'remap', :'WV2', :'TODO2', :'UADMIN');
			COMMIT;`)
		s.refused("a switch that leaves an open card behind is refused", app, "not remapped", `
			BEGIN;
			UPDATE boards SET workflow_version_id = :'WV2' WHERE id = :'BOARD';
			INSERT INTO board_version_events (board_id, workflow_version_id, actor_user_id) VALUES (:'BOARD', :'WV2', :'UADMIN');
			COMMIT;`)
		s.ok("board moves to v2; the open card is remapped Done -> Done", app, `
			BEGIN;
			UPDATE boards SET workflow_version_id = :'WV2' WHERE id = :'BOARD';
			INSERT INTO board_version_events (board_id, workflow_version_id, actor_user_id) VALUES (:'BOARD', :'WV2', :'UADMIN');
			UPDATE tasks SET workflow_version_id = :'WV2', column_id = :'DONE2', version = version + 1 WHERE id = :'T1';
			INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T1', 'remap', :'WV2', :'DONE2', :'UADMIN');
			COMMIT;`)
		s.ok("after the remap, Done -> Testing is judged in v2", app, `
			BEGIN;
			UPDATE tasks SET column_id = :'TESTING2', version = version + 1 WHERE id = :'T1';
			INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
			  VALUES ('71000000-0000-0000-0000-000000000011', :'T1', 'move', :'WV2', :'TESTING2', :'UINTERN');
			INSERT INTO reason_records (transition_id, code_set_id, code_id)
			  VALUES ('71000000-0000-0000-0000-000000000011', :CURSET, (SELECT id FROM reason_codes WHERE set_id = :CURSET AND intern_label = 'I overlooked something'));
			COMMIT;`)
		s.refused("a board cannot go back to an older version", app, "newer workflow version", `
			UPDATE boards SET workflow_version_id = :'WV1' WHERE id = :'BOARD';`)
		s.ok("v3 is published with its map", app, `
			BEGIN;
			INSERT INTO workflow_versions (id, definition_id, version, created_by) VALUES (:'WV3', :'WD', 3, :'UADMIN');
			INSERT INTO workflow_columns (id, version_id, column_key, name, position, is_terminal) VALUES
			  (:'TODO3', :'WV3', :'K1', 'To do', 0, false), (:'DOING3', :'WV3', :'K2', 'In progress', 1, false),
			  (:'TESTING3', :'WV3', :'K5', 'Testing', 2, false), (:'DONE3', :'WV3', :'K4', 'Done', 3, true);
			INSERT INTO workflow_column_maps VALUES
			  (:'WV2', :'TODO2', :'WV3', :'TODO3'), (:'WV2', :'DOING2', :'WV3', :'DOING3'),
			  (:'WV2', :'TESTING2', :'WV3', :'TESTING3'), (:'WV2', :'DONE2', :'WV3', :'DONE3');
			COMMIT;`)
		s.refused("a board change without its version event is refused", app, "disagree", `
			UPDATE boards SET workflow_version_id = :'WV3' WHERE id = :'BOARD';`)
	})

	s.section("settings (DEC22, DEC62)", func() {
		s.refused("retention cannot be zero", app, "from 1 to 120", `
			UPDATE settings SET value = '0', updated_by = :'UADMIN' WHERE key = 'retention.working_evidence_months';`)
		s.refused("retention cannot exceed 120 months", app, "from 1 to 120", `
			UPDATE settings SET value = '121', updated_by = :'UADMIN' WHERE key = 'retention.review_record_months';`)
		s.refused("the application cannot remove a setting", app, "permission denied", `
			DELETE FROM settings WHERE key = 'retention.working_evidence_months';`)
		s.refused("nor can the owner", owner, "never removed", `
			DELETE FROM settings WHERE key = 'retention.working_evidence_months';`)
		s.refused("the undo window cannot be stretched past an hour", app, "from 0 to 3600", `
			UPDATE settings SET value = '999999999', updated_by = :'UADMIN' WHERE key = 'undo.window_seconds';`)
		s.refused("a setting change must name who made it", app, "updated_by is required", `
			UPDATE settings SET value = '30', updated_by = NULL WHERE key = 'undo.window_seconds';`)
		s.returns("the database logged the seed and both changes of the undo window", app, "3|2", `
			SELECT count(*) || '|' || count(actor_user_id) FROM settings_changes WHERE key = 'undo.window_seconds';`)
		s.refused("the application cannot write the change log itself", app, "permission denied", `
			INSERT INTO settings_changes (key, new_value) VALUES ('undo.window_seconds', '5');`)
	})

	s.section("append-only and privileges (plan 4.6)", func() {
		s.refused("the application cannot update the ledger", app, "permission denied", `
			UPDATE transitions SET is_backward = false;`)
		s.refused("the application cannot delete the ledger", app, "permission denied", `
			DELETE FROM reason_records;`)
		s.refused("the application cannot truncate", app, "permission denied", `
			TRUNCATE transitions CASCADE;`)
		s.refused("even the owner cannot update the ledger", owner, "append-only", `
			UPDATE transitions SET is_backward = false;`)
		s.refused("even the owner cannot truncate", owner, "TRUNCATE is not allowed", `
			TRUNCATE audit_events;`)
		s.refused("the application cannot create tables", app, "permission denied", `
			CREATE TABLE sneaky (id int);`)
		s.refused("the application cannot create temporary tables", app, "permission denied", `
			CREATE TEMP TABLE sneaky (id int);`)
		s.refused("the application cannot alter tables", app, "must be owner", `
			ALTER TABLE transitions DISABLE TRIGGER ALL;`)
		s.refused("the application cannot read the erasure log", app, "permission denied", `
			SELECT count(*) FROM erasure_log;`)
		s.refused("retention can only empty author links, not rewrite events", retention, "permission denied", `
			UPDATE transitions SET is_backward = false;`)
		s.refused("the backup role cannot change anything", backup, "permission denied", `
			DELETE FROM jobs;`)
		s.ok("the application writes an audit entry; IP only on sign-in", app, `
			INSERT INTO audit_events (actor_user_id, action, outcome, ip) VALUES (:'UADMIN', 'auth.sign_in', 'ok', '10.0.0.5');`)
		s.refused("IP is refused on other audit events (DEC71)", app, "check constraint", `
			INSERT INTO audit_events (actor_user_id, action, outcome, ip) VALUES (:'UADMIN', 'settings.change', 'ok', '10.0.0.5');`)
		s.refused("an audit entry needs a defined action", app, "foreign key", `
			INSERT INTO audit_events (actor_user_id, action, outcome) VALUES (:'UADMIN', 'made.up', 'ok');`)
		s.refused("a job payload cannot carry a name or an email (DEC64)", app, "check constraint", `
			INSERT INTO jobs (kind, payload) VALUES ('notify', '{"name": "Ali Hassan", "email": "ali@acme.test"}');`)
		s.ok("a job payload of identifiers and codes is accepted", app, `
			INSERT INTO jobs (kind, payload) VALUES ('confirmation.reminder', '{"membership_id": "50000000-0000-0000-0000-000000000001", "attempt": 1, "ids": ["72000000-0000-0000-0000-000000000005"]}');`)
	})

	s.section("data inventory", func() {
		s.returns("every table is in the data inventory", owner, "0", `
			SELECT count(*) FROM pg_tables t WHERE schemaname = 'public'
			  AND NOT EXISTS (SELECT 1 FROM data_inventory d WHERE d.table_name = t.tablename);`)
		s.returns("every table refuses TRUNCATE", owner, "0", `
			SELECT count(*) FROM pg_tables t WHERE schemaname = 'public'
			  AND NOT EXISTS (SELECT 1 FROM pg_trigger g WHERE g.tgrelid = format('%I', t.tablename)::regclass AND g.tgname = 'no_truncate');`)
		s.returns("every table of evidence or accounts logs its own erasures", owner, "0", `
			SELECT count(*) FROM data_inventory d WHERE d.retention_class IN ('working_evidence', 'review_record', 'account')
			  AND NOT EXISTS (SELECT 1 FROM pg_trigger g WHERE g.tgrelid = format('%I', d.table_name)::regclass AND g.tgname = 'log_erasure');`)
		s.returns("every column pointing at users is a subject or an author column", owner, "0", `
			SELECT count(*) FROM (
			  SELECT cl.relname AS tbl, a.attname AS col
			  FROM pg_constraint c JOIN pg_class cl ON cl.oid = c.conrelid
			  JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = ANY (c.conkey)
			  WHERE c.contype = 'f' AND c.confrelid = 'users'::regclass
			) f
			WHERE NOT EXISTS (SELECT 1 FROM data_inventory d WHERE d.table_name = f.tbl
			                  AND (d.subject_column = f.col OR f.col = ANY (d.author_columns)));`)
		s.returns("every column pointing at memberships is the table's subject column", owner, "0", `
			SELECT count(*) FROM (
			  SELECT cl.relname AS tbl, a.attname AS col
			  FROM pg_constraint c JOIN pg_class cl ON cl.oid = c.conrelid
			  JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = ANY (c.conkey)
			  WHERE c.contype = 'f' AND c.confrelid = 'memberships'::regclass
			) f
			WHERE NOT EXISTS (SELECT 1 FROM data_inventory d WHERE d.table_name = f.tbl AND d.subject_column = f.col);`)
	})

	s.section("two writers at once", func() {
		s.ok("a card for the other intern, with two tags", app, `
			BEGIN;
			INSERT INTO tasks (id, board_id, workflow_version_id, column_id, assignee_membership_id, title, rank, created_by)
			  VALUES (:'T4', :'BOARD', :'WV2', :'TODO2', :'M2', 'Design the schema', 'm', :'UMENTOR2');
			INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T4', :GENERAL, 'add', :'UMENTOR2'), (:'T4', :'TAGSQL', 'add', :'UMENTOR2');
			INSERT INTO task_assignments (task_id, membership_id, actor_user_id) VALUES (:'T4', :'M2', :'UMENTOR2');
			INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T4', 'enter', :'WV2', :'TODO2', :'UMENTOR2');
			COMMIT;`)
		s.race("two people removing different tags at once cannot leave a task with none", "at least one skill tag", `
			BEGIN;
			INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T4', :GENERAL, 'remove', :'UMENTOR2');`, `
			INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T4', :'TAGSQL', 'remove', :'UMENTOR2');`)
		s.race("a card created while the board switches version cannot land on the old version", "current workflow version", `
			BEGIN;
			UPDATE boards SET workflow_version_id = :'WV3' WHERE id = :'BOARD';
			INSERT INTO board_version_events (board_id, workflow_version_id, actor_user_id) VALUES (:'BOARD', :'WV3', :'UADMIN');
			UPDATE tasks t SET workflow_version_id = :'WV3', column_id = m.to_column_id, version = t.version + 1
			  FROM workflow_column_maps m
			  WHERE t.board_id = :'BOARD' AND t.closed_at IS NULL
			    AND m.from_version_id = :'WV2' AND m.to_version_id = :'WV3' AND m.from_column_id = t.column_id;
			INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id)
			  SELECT id, 'remap', :'WV3', column_id, :'UADMIN' FROM tasks WHERE board_id = :'BOARD' AND closed_at IS NULL;`, `
			BEGIN;
			INSERT INTO tasks (id, board_id, workflow_version_id, column_id, assignee_membership_id, title, rank, created_by)
			  VALUES (:'T5', :'BOARD', :'WV2', :'TODO2', :'M2', 'Late card', 'x', :'UMENTOR2');
			INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T5', :GENERAL, 'add', :'UMENTOR2');
			INSERT INTO task_assignments (task_id, membership_id, actor_user_id) VALUES (:'T5', :'M2', :'UMENTOR2');
			INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T5', 'enter', :'WV2', :'TODO2', :'UMENTOR2');
			COMMIT;`)
		s.returns("after the switch every open card is on v3", app, "0", `
			SELECT count(*) FROM tasks WHERE closed_at IS NULL AND workflow_version_id <> :'WV3';`)
	})

	s.section("backup and restore (DEC33)", s.backupAndRestore)

	s.section("erasure of one person on request (DEC7, DEC61, DEC67), as the retention role", func() {
		s.refused("a user with author links cannot be deleted directly", retention, "foreign key", `
			DELETE FROM users WHERE id = :'UMENTOR';`)
		s.refused("evidence cannot be deleted without a declared erasure run", retention, "declare the erasure run", `
			DELETE FROM membership_mentor_events WHERE membership_id = :'M1';`)
		s.ok("erase intern M1 in dependency order; the database logs every row", retention, `
			BEGIN;
			SELECT set_config('mile.erasure_run', :'RUN', true), set_config('mile.erasure_cause', 'request', true);
			-- step 1: queued work that points at the membership
			UPDATE jobs SET state = 'cancelled' WHERE state IN ('pending', 'running') AND payload ->> 'membership_id' = :'M1';
			-- step 4: reasons, confirmations, undo links
			DELETE FROM reason_confirmations WHERE reason_record_id IN (SELECT id FROM reason_records WHERE subject_membership_id = :'M1');
			DELETE FROM transition_undos WHERE undone_transition_id IN (SELECT id FROM transitions WHERE subject_membership_id = :'M1');
			DELETE FROM reason_records WHERE subject_membership_id = :'M1';
			-- step 5: transitions, blocks, scope changes, closures
			DELETE FROM block_approvals WHERE block_event_id IN (SELECT id FROM block_events WHERE subject_membership_id = :'M1');
			DELETE FROM block_events WHERE subject_membership_id = :'M1';
			DELETE FROM scope_changes WHERE subject_membership_id = :'M1';
			DELETE FROM task_closures WHERE subject_membership_id = :'M1';
			DELETE FROM transitions WHERE subject_membership_id = :'M1';
			-- step 6: tag history, edit records, assignments, then the tasks
			DELETE FROM task_tag_events WHERE task_id IN (SELECT id FROM tasks WHERE assignee_membership_id = :'M1');
			DELETE FROM task_edits WHERE task_id IN (SELECT id FROM tasks WHERE assignee_membership_id = :'M1');
			DELETE FROM task_assignments WHERE task_id IN (SELECT id FROM tasks WHERE assignee_membership_id = :'M1');
			DELETE FROM tasks WHERE assignee_membership_id = :'M1';
			-- step 7: mentor links and the membership
			DELETE FROM membership_mentor_events WHERE membership_id = :'M1';
			DELETE FROM memberships WHERE id = :'M1';
			-- step 8: the account, after emptying every author link the data inventory names
			DO $$
			DECLARE r record; c text;
			BEGIN
			  FOR r IN SELECT table_name, author_columns FROM data_inventory WHERE cardinality(author_columns) > 0 LOOP
			    FOREACH c IN ARRAY r.author_columns LOOP
			      EXECUTE format('UPDATE %I SET %I = NULL WHERE %I = %L', r.table_name, c, c, '30000000-0000-0000-0000-000000000004');
			    END LOOP;
			  END LOOP;
			END $$;
			DELETE FROM users WHERE id = :'UINTERN';
			INSERT INTO audit_events (action, target_kind, target_id, outcome) VALUES ('erasure.request', 'run', :'RUN', 'ok');
			COMMIT;`)
		s.returns("nothing about the intern remains", retention, "0", `
			SELECT (SELECT count(*) FROM memberships WHERE id = :'M1') + (SELECT count(*) FROM users WHERE id = :'UINTERN')
			     + (SELECT count(*) FROM transitions WHERE subject_membership_id = :'M1')
			     + (SELECT count(*) FROM task_tag_events WHERE subject_membership_id = :'M1')
			     + (SELECT count(*) FROM tasks WHERE assignee_membership_id = :'M1');`)
		s.returns("the erasure log names every erased row, and the run is in the audit log", retention, "true|1", `
			SELECT (count(*) > 30)::text || '|' || (SELECT count(*) FROM audit_events WHERE action = 'erasure.request' AND target_id = :'RUN')
			FROM erasure_log WHERE run_id = :'RUN';`)
		s.refused("nobody can delete from the erasure log, the owner included", owner, "cannot be changed", `
			DELETE FROM erasure_log;`)
		s.returns("the other intern's card and history are untouched", retention, "1|3", `
			SELECT (SELECT count(*) FROM tasks WHERE assignee_membership_id = :'M2') || '|' || (SELECT count(*) FROM task_tag_events WHERE subject_membership_id = :'M2');`)
		s.ok("a mentor can be erased once their author links are emptied", retention, `
			BEGIN;
			SELECT set_config('mile.erasure_run', gen_random_uuid()::text, true), set_config('mile.erasure_cause', 'request', true);
			DO $$
			DECLARE r record; c text;
			BEGIN
			  FOR r IN SELECT table_name, author_columns FROM data_inventory WHERE cardinality(author_columns) > 0 LOOP
			    FOREACH c IN ARRAY r.author_columns LOOP
			      EXECUTE format('UPDATE %I SET %I = NULL WHERE %I = %L', r.table_name, c, c, '30000000-0000-0000-0000-000000000003');
			    END LOOP;
			  END LOOP;
			END $$;
			DELETE FROM users WHERE id = :'UMENTOR2';
			COMMIT;`)
		s.returns("the departed mentor's records stay with the intern, with the author emptied", retention, "1|0|1", `
			SELECT (SELECT count(*) || '|' || count(mentor_user_id) FROM membership_mentor_events WHERE membership_id = :'M2')
			       || '|' || (SELECT count(*) FROM tasks WHERE assignee_membership_id = :'M2' AND created_by IS NULL);`)
	})
}

// TestSchemaScope checks the rules that keep one department's work out of
// another's, and that the settings log never holds a secret.
func TestSchemaScope(t *testing.T) {
	t.Parallel()
	s := newSchemaTest(t)
	s.ok("one department with a board", app, seedSQL)
	s.ok("a task on it", app, seedTaskSQL)
	s.ok("a second department with its own cohort, intern and tag", app, `
		BEGIN;
		INSERT INTO departments (id, organisation_id, name) VALUES (:'DEP2', :'ORG', 'Design');
		INSERT INTO skill_tags (id, department_id, name) VALUES (:'TAG2', :'DEP2', 'Figma');
		INSERT INTO cohorts (id, department_id, name, starts_on, ends_on, created_by)
		  VALUES (:'COH2', :'DEP2', 'Design, Summer 2026', '2026-07-01', '2026-09-30', :'UADMIN');
		INSERT INTO memberships (id, cohort_id, user_id, joined_on) VALUES (:'M3', :'COH2', :'UINTERN2', '2026-07-01');
		COMMIT;`)
	s.refused("a board cannot follow another department's workflow", app, "must belong to one department", `
		INSERT INTO boards (cohort_id, definition_id, workflow_version_id) VALUES (:'COH2', :'WD', :'WV1');`)
	s.refused("a task cannot carry another department's tag", app, "must belong to one department", `
		INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T1', :'TAG2', 'add', :'UMENTOR');`)
	s.refused("a task cannot be assigned to an intern of another cohort", app, "membership in the board's cohort", `
		UPDATE tasks SET assignee_membership_id = :'M3', version = version + 1 WHERE id = :'T1';`)
	s.refused("a board cannot move to another cohort", owner, "cannot change cohort", `
		UPDATE boards SET cohort_id = :'COH2' WHERE id = :'BOARD';`)
	s.ok("store a secret setting, then change it", app, `
		INSERT INTO settings (key, secret, updated_by) VALUES ('mail.password', 'first-ciphertext', :'UADMIN');
		UPDATE settings SET secret = 'second-ciphertext', updated_by = :'UADMIN' WHERE key = 'mail.password';`)
	s.returns("the settings log records both changes and neither value", app, "2|2|0|0", `
		SELECT count(*), count(*) FILTER (WHERE secret_changed), count(old_value), count(new_value)
		FROM settings_changes WHERE key = 'mail.password';`)
}
