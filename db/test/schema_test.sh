#!/bin/bash
# Phase 2 schema tests against a real PostgreSQL, run as the real roles (plan Phase 2 gate).
#
# Needs PGHOST/PGPORT pointing at a server where db/roles.sql and every up migration have been applied
# to an empty database. PGADMIN names a role that may create and drop a database (default: postgres);
# it is used only for the restore round trip.
#
# Usage: PGADMIN=postgres db/test/schema_test.sh
set -u
PASS=0; FAIL=0
PGADMIN=${PGADMIN:-postgres}
PGBIN=${PGBIN:-$(dirname "$(command -v pg_dump)")}

V=(
  -v ORG=10000000-0000-0000-0000-000000000001 -v DEP=20000000-0000-0000-0000-000000000001
  -v UADMIN=30000000-0000-0000-0000-000000000001 -v UMENTOR=30000000-0000-0000-0000-000000000002
  -v UMENTOR2=30000000-0000-0000-0000-000000000003 -v UINTERN=30000000-0000-0000-0000-000000000004
  -v UINTERN2=30000000-0000-0000-0000-000000000005
  -v COH=40000000-0000-0000-0000-000000000001
  -v M1=50000000-0000-0000-0000-000000000001 -v M2=50000000-0000-0000-0000-000000000002
  -v WD=60000000-0000-0000-0000-000000000001
  -v WV1=61000000-0000-0000-0000-000000000001 -v WV2=61000000-0000-0000-0000-000000000002
  -v WV3=61000000-0000-0000-0000-000000000003
  -v TODO=62000000-0000-0000-0000-000000000001 -v DOING=62000000-0000-0000-0000-000000000002
  -v REVIEW=62000000-0000-0000-0000-000000000003 -v DONE=62000000-0000-0000-0000-000000000004
  -v TODO2=62000000-0000-0000-0000-000000000011 -v DOING2=62000000-0000-0000-0000-000000000012
  -v TESTING2=62000000-0000-0000-0000-000000000013 -v DONE2=62000000-0000-0000-0000-000000000014
  -v TODO3=62000000-0000-0000-0000-000000000021 -v DOING3=62000000-0000-0000-0000-000000000022
  -v TESTING3=62000000-0000-0000-0000-000000000023 -v DONE3=62000000-0000-0000-0000-000000000024
  -v K1=63000000-0000-0000-0000-000000000001 -v K2=63000000-0000-0000-0000-000000000002
  -v K3=63000000-0000-0000-0000-000000000003 -v K4=63000000-0000-0000-0000-000000000004
  -v K5=63000000-0000-0000-0000-000000000005
  -v BOARD=64000000-0000-0000-0000-000000000001 -v TAGSQL=65000000-0000-0000-0000-000000000002
  -v T1=70000000-0000-0000-0000-000000000001 -v T2=70000000-0000-0000-0000-000000000002
  -v T3=70000000-0000-0000-0000-000000000003 -v T4=70000000-0000-0000-0000-000000000004
  -v T5=70000000-0000-0000-0000-000000000005
  -v RUN=80000000-0000-0000-0000-000000000001
)
sql() { psql -X -q -v ON_ERROR_STOP=1 "${V[@]}" -U "$1" -d "${2:-mile}" 2>&1; }

ok() {  # name user  (SQL on stdin) -> must succeed
  local out; out=$(sql "$2"); local rc=$?
  if [ $rc -eq 0 ]; then PASS=$((PASS+1)); echo "PASS  $1"; else FAIL=$((FAIL+1)); echo "FAIL  $1"; echo "      $out"; fi
}
bad() { # name user expected-error-substring  (SQL on stdin) -> must fail with that error
  local out; out=$(sql "$2"); local rc=$?
  if [ $rc -ne 0 ] && grep -qi -- "$3" <<<"$out"; then PASS=$((PASS+1)); echo "PASS  $1"
  else FAIL=$((FAIL+1)); echo "FAIL  $1 (expected: $3)"; echo "      rc=$rc $out"; fi
}
is() {  # name user expected-value  (SQL on stdin returning one value)
  local out; out=$(psql -X -q -t -A -v ON_ERROR_STOP=1 "${V[@]}" -U "$2" -d "${4:-mile}" 2>&1)
  if [ "$out" = "$3" ]; then PASS=$((PASS+1)); echo "PASS  $1"
  else FAIL=$((FAIL+1)); echo "FAIL  $1 (expected '$3', got '$out')"; fi
}
race() { # name expected-error-in-second  -- runs /tmp/race_a.sql, and 0.7 s later /tmp/race_b.sql
  psql -X -q -v ON_ERROR_STOP=1 "${V[@]}" -U $APP -d mile -f /tmp/race_a.sql >/tmp/race_a.out 2>&1 &
  local pa=$!; sleep 0.7
  local out; out=$(psql -X -q -v ON_ERROR_STOP=1 "${V[@]}" -U $APP -d mile -f /tmp/race_b.sql 2>&1); local rb=$?
  wait $pa; local ra=$?
  if [ $ra -eq 0 ] && [ $rb -ne 0 ] && grep -qi -- "$2" <<<"$out"; then PASS=$((PASS+1)); echo "PASS  $1"
  else FAIL=$((FAIL+1)); echo "FAIL  $1 (first rc=$ra, second rc=$rb, expected: $2)"; cat /tmp/race_a.out; echo "      $out"; fi
}

APP=mile_app; RET=mile_retention_job; BAK=mile_backup_job; OWN=mile_migrator
GENERAL="(SELECT id FROM skill_tags WHERE department_id = :'DEP' AND name = 'General')"
CURSET="(SELECT id FROM reason_code_set_current)"
code() { echo "(SELECT id FROM reason_codes WHERE set_id = $CURSET AND $1)"; }

echo "== setup, as the application role"
ok "organisation, department, people, cohort, board" $APP <<'SQL'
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
COMMIT;
SQL
is "department got the General tag" $APP 1 <<'SQL'
SELECT count(*) FROM skill_tags WHERE department_id = :'DEP' AND name = 'General';
SQL
is "seeded reason set v1 has 7 codes, 1 mentor-only" $APP "7|1" <<'SQL'
SELECT count(*) || '|' || count(*) FILTER (WHERE intern_label IS NULL) FROM reason_codes;
SQL

echo "== published definitions never change (ADR-07 section 2, DEC13)"
bad "a version without a terminal column is refused" $APP "terminal" <<'SQL'
BEGIN;
INSERT INTO workflow_versions (id, definition_id, version) VALUES ('61000000-0000-0000-0000-000000000099', :'WD', 99);
INSERT INTO workflow_columns (version_id, column_key, name, position) VALUES ('61000000-0000-0000-0000-000000000099', gen_random_uuid(), 'Only', 0);
COMMIT;
SQL
bad "a published column cannot be renamed" $APP "permission denied" <<'SQL'
UPDATE workflow_columns SET name = 'Doing it' WHERE id = :'DOING';
SQL
bad "even the owner cannot change a published column" $OWN "append-only" <<'SQL'
UPDATE workflow_columns SET name = 'Doing it' WHERE id = :'DOING';
SQL
bad "a published workflow version cannot gain a column" $APP "cannot gain columns" <<'SQL'
INSERT INTO workflow_columns (version_id, column_key, name, position) VALUES (:'WV1', gen_random_uuid(), 'Sneaked in', 9);
SQL
bad "a published reason code set cannot gain a code" $APP "cannot gain codes" <<'SQL'
INSERT INTO reason_codes (set_id, code_key, intern_label, flag, position)
  SELECT id, gen_random_uuid(), 'Not my fault', 'does_not_count', 50 FROM reason_code_sets;
SQL
bad "a reason code set must offer both lists" $APP "one intern reason and one mentor reason" <<'SQL'
BEGIN;
INSERT INTO reason_code_sets (id, version) VALUES ('74000000-0000-0000-0000-000000000050', 50);
INSERT INTO reason_codes (set_id, code_key, mentor_label, flag, position)
  VALUES ('74000000-0000-0000-0000-000000000050', gen_random_uuid(), 'Mentors only', 'counts', 0);
COMMIT;
SQL

echo "== people and dates (DEC28, DEC62)"
bad "an intern cannot be their own mentor" $APP "own mentor" <<'SQL'
INSERT INTO membership_mentor_events (membership_id, mentor_user_id, action, actor_user_id) VALUES (:'M1', :'UINTERN', 'add', :'UADMIN');
SQL
bad "the same mentor cannot be added twice" $APP "already a mentor" <<'SQL'
INSERT INTO membership_mentor_events (membership_id, mentor_user_id, action, actor_user_id) VALUES (:'M1', :'UMENTOR', 'add', :'UADMIN');
SQL
bad "a membership cannot end after its cohort" $APP "after its cohort ends" <<'SQL'
UPDATE memberships SET left_on = '2099-01-01' WHERE id = :'M2';
SQL
bad "a cohort cannot run longer than five years" $APP "five_years" <<'SQL'
UPDATE cohorts SET ends_on = '2099-01-01' WHERE id = :'COH';
SQL
bad "a cohort cannot be shortened past a membership" $APP "cannot end before" <<'SQL'
BEGIN;
UPDATE memberships SET left_on = '2026-09-20' WHERE id = :'M2';
UPDATE cohorts SET ends_on = '2026-09-10' WHERE id = :'COH';
COMMIT;
SQL

echo "== task creation"
ok "create a task with tag, assignment and enter event" $APP <<SQL
BEGIN;
INSERT INTO tasks (id, board_id, workflow_version_id, column_id, assignee_membership_id, title, rank, created_by)
  VALUES (:'T1', :'BOARD', :'WV1', :'TODO', :'M1', 'Build the login page', 'm', :'UMENTOR');
INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T1', $GENERAL, 'add', :'UMENTOR');
INSERT INTO task_assignments (task_id, membership_id, actor_user_id) VALUES (:'T1', :'M1', :'UMENTOR');
INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id, occurred_at)
  VALUES (:'T1', 'enter', :'WV1', :'TODO', :'UMENTOR', '2000-01-01');
COMMIT;
SQL
is "the database clock replaced the client's time" $APP t <<'SQL'
SELECT occurred_at > now() - interval '1 minute' FROM transitions WHERE task_id = :'T1' AND kind = 'enter';
SQL
bad "a task without a tag is refused at commit" $APP "skill tag" <<'SQL'
BEGIN;
INSERT INTO tasks (id, board_id, workflow_version_id, column_id, assignee_membership_id, title, rank, created_by)
  VALUES (:'T3', :'BOARD', :'WV1', :'TODO', :'M1', 'No tag', 'n', :'UMENTOR');
INSERT INTO task_assignments (task_id, membership_id, actor_user_id) VALUES (:'T3', :'M1', :'UMENTOR');
INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T3', 'enter', :'WV1', :'TODO', :'UMENTOR');
COMMIT;
SQL
bad "a task without its enter event is refused at commit" $APP "no matching transition" <<SQL
BEGIN;
INSERT INTO tasks (id, board_id, workflow_version_id, column_id, assignee_membership_id, title, rank, created_by)
  VALUES (:'T3', :'BOARD', :'WV1', :'TODO', :'M1', 'No enter', 'n', :'UMENTOR');
INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T3', $GENERAL, 'add', :'UMENTOR');
INSERT INTO task_assignments (task_id, membership_id, actor_user_id) VALUES (:'T3', :'M1', :'UMENTOR');
COMMIT;
SQL
bad "a task cannot start in a terminal column" $APP "non-terminal" <<'SQL'
INSERT INTO tasks (board_id, workflow_version_id, column_id, assignee_membership_id, title, rank)
  VALUES (:'BOARD', :'WV1', :'DONE', :'M1', 'Already done', 'z');
SQL

echo "== moves, versions and the backward rule (ADR-07 sections 4, 6, 12)"
ok "forward move To do -> Review needs no reason" $APP <<'SQL'
BEGIN;
UPDATE tasks SET column_id = :'REVIEW', version = version + 1 WHERE id = :'T1' AND version = 1;
INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T1', 'move', :'WV1', :'REVIEW', :'UINTERN');
COMMIT;
SQL
is "source column and duration came from the database" $APP "true|true|false" <<'SQL'
SELECT (from_column_id = :'TODO')::text || '|' || (time_in_prev_state_ms >= 0)::text || '|' || is_backward::text
FROM transitions WHERE task_id = :'T1' AND kind = 'move';
SQL
bad "a stale version is refused" $APP "raise its version by exactly 1" <<'SQL'
UPDATE tasks SET title = 'Stale edit', version = 2 WHERE id = :'T1';
SQL
bad "an edit that does not raise the version is refused" $APP "raise its version by exactly 1" <<'SQL'
UPDATE tasks SET title = 'No bump' WHERE id = :'T1';
SQL
ok "reordering inside a column keeps the version" $APP <<'SQL'
UPDATE tasks SET rank = 'p' WHERE id = :'T1';
SQL
bad "a version raised with no event behind it is refused at commit" $APP "has no event" <<'SQL'
UPDATE tasks SET rank = 'q', version = version + 1 WHERE id = :'T1';
SQL
bad "a text edit without its edit record is refused" $APP "task_edits row" <<'SQL'
UPDATE tasks SET title = 'Build the sign-in page', version = version + 1 WHERE id = :'T1';
SQL
bad "an edit record must name the fields that changed" $APP "naming exactly" <<'SQL'
BEGIN;
UPDATE tasks SET title = 'Build the sign-in page', version = version + 1 WHERE id = :'T1';
INSERT INTO task_edits (task_id, changed, actor_user_id) VALUES (:'T1', '{description}', :'UINTERN');
COMMIT;
SQL
ok "a text edit with its edit record" $APP <<'SQL'
BEGIN;
UPDATE tasks SET title = 'Build the sign-in page', version = version + 1 WHERE id = :'T1';
INSERT INTO task_edits (task_id, changed, actor_user_id) VALUES (:'T1', '{title}', :'UINTERN');
COMMIT;
SQL
bad "a drop into the same column is not a transition" $APP "same column" <<'SQL'
BEGIN;
UPDATE tasks SET version = version + 1 WHERE id = :'T1';
INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T1', 'move', :'WV1', :'REVIEW', :'UINTERN');
COMMIT;
SQL
bad "a backward move without a reason is refused at commit (428)" $APP "needs a reason" <<'SQL'
BEGIN;
UPDATE tasks SET column_id = :'DOING', version = version + 1 WHERE id = :'T1';
INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T1', 'move', :'WV1', :'DOING', :'UINTERN');
COMMIT;
SQL
bad "an intern cannot use a mentor-only code, even by claiming the mentor list" $APP "not on the intern list" <<SQL
BEGIN;
UPDATE tasks SET column_id = :'DOING', version = version + 1 WHERE id = :'T1';
INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
  VALUES ('71000000-0000-0000-0000-000000000001', :'T1', 'move', :'WV1', :'DOING', :'UINTERN');
INSERT INTO reason_records (transition_id, code_set_id, code_id, list_used)
  VALUES ('71000000-0000-0000-0000-000000000001', $CURSET, $(code "mentor_label = 'My brief was unclear'"), 'mentor');
COMMIT;
SQL
ok "backward move by the intern with an excusing reason" $APP <<SQL
BEGIN;
UPDATE tasks SET column_id = :'DOING', version = version + 1 WHERE id = :'T1';
INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
  VALUES ('71000000-0000-0000-0000-000000000002', :'T1', 'move', :'WV1', :'DOING', :'UINTERN');
INSERT INTO reason_records (id, transition_id, code_set_id, code_id, list_used)
  VALUES ('72000000-0000-0000-0000-000000000002', '71000000-0000-0000-0000-000000000002', $CURSET, $(code "intern_label = 'By mistake'"), 'mentor');
COMMIT;
SQL
is "the database chose the intern list; the reason is pending; subject and actor are right" $APP "pending|intern|true|true" <<'SQL'
SELECT s.status || '|' || r.list_used || '|' || (r.subject_membership_id = :'M1')::text || '|' || (r.actor_user_id = :'UINTERN')::text
FROM reason_status s JOIN reason_records r ON r.id = s.reason_record_id
WHERE s.reason_record_id = '72000000-0000-0000-0000-000000000002';
SQL

echo "== undo (ADR-07 section 11)"
bad "someone other than the mover cannot undo" $APP "only the person who made the move" <<'SQL'
BEGIN;
UPDATE tasks SET column_id = :'REVIEW', version = version + 1 WHERE id = :'T1';
INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
  VALUES ('71000000-0000-0000-0000-000000000003', :'T1', 'undo', :'WV1', :'REVIEW', :'UMENTOR');
INSERT INTO transition_undos VALUES ('71000000-0000-0000-0000-000000000002', '71000000-0000-0000-0000-000000000003');
COMMIT;
SQL
ok "the mover undoes inside the window" $APP <<'SQL'
BEGIN;
UPDATE tasks SET column_id = :'REVIEW', version = version + 1 WHERE id = :'T1';
INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
  VALUES ('71000000-0000-0000-0000-000000000004', :'T1', 'undo', :'WV1', :'REVIEW', :'UINTERN');
INSERT INTO transition_undos VALUES ('71000000-0000-0000-0000-000000000002', '71000000-0000-0000-0000-000000000004');
COMMIT;
SQL
is "the undo cancelled the pending confirmation; the undo is not backward" $APP "cancelled|false" <<'SQL'
SELECT s.status || '|' || (SELECT is_backward::text FROM transitions WHERE id = '71000000-0000-0000-0000-000000000004')
FROM reason_status s WHERE s.reason_record_id = '72000000-0000-0000-0000-000000000002';
SQL
bad "a cancelled confirmation cannot be settled" $APP "undone" <<'SQL'
INSERT INTO reason_confirmations (reason_record_id, outcome, actor_user_id)
  VALUES ('72000000-0000-0000-0000-000000000002', 'confirmed', :'UMENTOR');
SQL

echo "== confirmation (DEC28, DEC53)"
ok "another backward move with an excusing reason" $APP <<SQL
BEGIN;
UPDATE tasks SET column_id = :'TODO', version = version + 1 WHERE id = :'T1';
INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
  VALUES ('71000000-0000-0000-0000-000000000005', :'T1', 'move', :'WV1', :'TODO', :'UINTERN');
INSERT INTO reason_records (id, transition_id, code_set_id, code_id)
  VALUES ('72000000-0000-0000-0000-000000000005', '71000000-0000-0000-0000-000000000005', $CURSET, $(code "intern_label = 'The requirements changed'"));
COMMIT;
SQL
bad "the undo is refused once the task changed" $APP "changed since the move" <<'SQL'
BEGIN;
UPDATE tasks SET description = 'Edited meanwhile', version = version + 1 WHERE id = :'T1';
INSERT INTO task_edits (task_id, changed, actor_user_id) VALUES (:'T1', '{description}', :'UMENTOR');
UPDATE tasks SET column_id = :'REVIEW', version = version + 1 WHERE id = :'T1';
INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
  VALUES ('71000000-0000-0000-0000-000000000006', :'T1', 'undo', :'WV1', :'REVIEW', :'UINTERN');
INSERT INTO transition_undos VALUES ('71000000-0000-0000-0000-000000000005', '71000000-0000-0000-0000-000000000006');
COMMIT;
SQL
bad "an intern cannot settle their own reason" $APP "own reason" <<'SQL'
INSERT INTO reason_confirmations (reason_record_id, outcome, actor_user_id)
  VALUES ('72000000-0000-0000-0000-000000000005', 'confirmed', :'UINTERN');
SQL
bad "a rejection needs a mentor-list replacement" $APP "mentor list" <<'SQL'
INSERT INTO reason_confirmations (reason_record_id, outcome, actor_user_id)
  VALUES ('72000000-0000-0000-0000-000000000005', 'rejected', :'UMENTOR');
SQL
ok "the mentor rejects it with a mentor-list reason" $APP <<SQL
INSERT INTO reason_confirmations (reason_record_id, outcome, replacement_code_set_id, replacement_code_id, actor_user_id)
  VALUES ('72000000-0000-0000-0000-000000000005', 'rejected', $CURSET, $(code "mentor_label = 'Misread the requirements'"), :'UMENTOR');
SQL
is "the intern can see the rejection and the reason that replaced it" $APP "rejected|Misread the requirements" <<'SQL'
SELECT s.status || '|' || c.mentor_label FROM reason_status s JOIN reason_codes c ON c.id = s.effective_code_id
WHERE s.reason_record_id = '72000000-0000-0000-0000-000000000005';
SQL
bad "a reason is settled only once" $APP "duplicate key" <<'SQL'
INSERT INTO reason_confirmations (reason_record_id, outcome, actor_user_id)
  VALUES ('72000000-0000-0000-0000-000000000005', 'confirmed', :'UMENTOR');
SQL
ok "a mentor's backward move with a mentor reason" $APP <<SQL
BEGIN;
UPDATE tasks SET column_id = :'DONE', version = version + 1 WHERE id = :'T1';
INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T1', 'move', :'WV1', :'DONE', :'UINTERN');
UPDATE tasks SET column_id = :'REVIEW', version = version + 1 WHERE id = :'T1';
INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
  VALUES ('71000000-0000-0000-0000-000000000007', :'T1', 'move', :'WV1', :'REVIEW', :'UMENTOR');
INSERT INTO reason_records (id, transition_id, code_set_id, code_id)
  VALUES ('72000000-0000-0000-0000-000000000007', '71000000-0000-0000-0000-000000000007', $CURSET, $(code "mentor_label = 'Requirements changed'"));
COMMIT;
SQL
is "a move out of the terminal column was backward; the mentor's reason is final" $APP "true|mentor|final" <<'SQL'
SELECT (SELECT is_backward::text FROM transitions WHERE id = '71000000-0000-0000-0000-000000000007') || '|' || list_used || '|' || status
FROM reason_status WHERE reason_record_id = '72000000-0000-0000-0000-000000000007';
SQL
bad "a final reason takes no confirmation" $APP "final when chosen" <<'SQL'
INSERT INTO reason_confirmations (reason_record_id, outcome, actor_user_id)
  VALUES ('72000000-0000-0000-0000-000000000007', 'confirmed', :'UMENTOR');
SQL

echo "== undo window"
ok "shorten the undo window to 1 second" $APP <<'SQL'
UPDATE settings SET value = '1', updated_by = :'UADMIN' WHERE key = 'undo.window_seconds';
SQL
ok "a forward move, then a pause" $APP <<'SQL'
BEGIN;
UPDATE tasks SET column_id = :'DONE', version = version + 1 WHERE id = :'T1';
INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
  VALUES ('71000000-0000-0000-0000-000000000008', :'T1', 'move', :'WV1', :'DONE', :'UINTERN');
COMMIT;
SELECT pg_sleep(1.5);
SQL
bad "an undo after the window is refused" $APP "undo window" <<'SQL'
BEGIN;
UPDATE tasks SET column_id = :'REVIEW', version = version + 1 WHERE id = :'T1';
INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
  VALUES ('71000000-0000-0000-0000-000000000009', :'T1', 'undo', :'WV1', :'REVIEW', :'UINTERN');
INSERT INTO transition_undos VALUES ('71000000-0000-0000-0000-000000000008', '71000000-0000-0000-0000-000000000009');
COMMIT;
SQL
ok "restore the window" $APP <<'SQL'
UPDATE settings SET value = '60', updated_by = :'UADMIN' WHERE key = 'undo.window_seconds';
SQL

echo "== blocks, scope changes, closure (ADR-07 sections 7 to 9, DEC69, DEC81)"
ok "second task, created by the intern in Doing" $APP <<SQL
BEGIN;
INSERT INTO tasks (id, board_id, workflow_version_id, column_id, assignee_membership_id, title, rank, created_by)
  VALUES (:'T2', :'BOARD', :'WV1', :'DOING', :'M1', 'Write tests', 'm', :'UINTERN');
INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T2', $GENERAL, 'add', :'UINTERN');
INSERT INTO task_assignments (task_id, membership_id, actor_user_id) VALUES (:'T2', :'M1', :'UINTERN');
INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T2', 'enter', :'WV1', :'DOING', :'UINTERN');
COMMIT;
SQL
bad "a block needs a note" $APP "check constraint" <<'SQL'
BEGIN;
UPDATE tasks SET is_blocked = true, version = version + 1 WHERE id = :'T2';
INSERT INTO block_events (task_id, action, actor_user_id) VALUES (:'T2', 'set', :'UINTERN');
COMMIT;
SQL
bad "the blocked flag needs its event" $APP "blocked flag has no matching" <<'SQL'
UPDATE tasks SET is_blocked = true, version = version + 1 WHERE id = :'T2';
SQL
bad "a mentor's block must be approved when it is set" $APP "approved when set" <<'SQL'
BEGIN;
UPDATE tasks SET is_blocked = true, version = version + 1 WHERE id = :'T2';
INSERT INTO block_events (task_id, action, note, actor_user_id) VALUES (:'T2', 'set', 'Waiting for a design decision', :'UMENTOR');
COMMIT;
SQL
ok "an intern blocks with a note" $APP <<'SQL'
BEGIN;
UPDATE tasks SET is_blocked = true, version = version + 1 WHERE id = :'T2';
INSERT INTO block_events (id, task_id, action, note, actor_user_id)
  VALUES ('73000000-0000-0000-0000-000000000001', :'T2', 'set', 'Waiting for the staging database from IT', :'UINTERN');
COMMIT;
SQL
bad "an intern cannot approve a block on their own task" $APP "own task" <<'SQL'
INSERT INTO block_approvals (block_event_id, outcome, actor_user_id) VALUES ('73000000-0000-0000-0000-000000000001', 'approved', :'UINTERN');
SQL
ok "a mentor approves it" $APP <<'SQL'
INSERT INTO block_approvals (block_event_id, outcome, actor_user_id) VALUES ('73000000-0000-0000-0000-000000000001', 'approved', :'UMENTOR');
SQL
ok "a blocked card can still move; then the block is cleared" $APP <<'SQL'
BEGIN;
UPDATE tasks SET column_id = :'REVIEW', version = version + 1 WHERE id = :'T2';
INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T2', 'move', :'WV1', :'REVIEW', :'UINTERN');
UPDATE tasks SET is_blocked = false, version = version + 1 WHERE id = :'T2';
INSERT INTO block_events (task_id, action, actor_user_id) VALUES (:'T2', 'clear', :'UINTERN');
COMMIT;
SQL
is "the block interval is closed and approved" $APP "true|approved" <<'SQL'
SELECT (ended_at IS NOT NULL)::text || '|' || approval FROM block_intervals WHERE block_event_id = '73000000-0000-0000-0000-000000000001';
SQL
bad "the intern cannot mark a scope change on their own task" $APP "only a mentor or administrator" <<'SQL'
BEGIN;
UPDATE tasks SET version = version + 1 WHERE id = :'T2';
INSERT INTO scope_changes (task_id, actor_user_id) VALUES (:'T2', :'UINTERN');
COMMIT;
SQL
ok "a mentor marks a scope change with no text edit" $APP <<'SQL'
BEGIN;
UPDATE tasks SET version = version + 1 WHERE id = :'T2';
INSERT INTO scope_changes (task_id, actor_user_id) VALUES (:'T2', :'UMENTOR');
COMMIT;
SQL
bad "a finished task cannot be abandoned" $APP "terminal column" <<'SQL'
BEGIN;
UPDATE tasks SET column_id = :'DONE', version = version + 1 WHERE id = :'T2';
INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T2', 'move', :'WV1', :'DONE', :'UINTERN');
UPDATE tasks SET closed_at = now(), version = version + 1 WHERE id = :'T2';
INSERT INTO task_closures (task_id, note, actor_user_id) VALUES (:'T2', 'Dropped', :'UMENTOR');
COMMIT;
SQL
bad "the intern cannot abandon their own task" $APP "only a mentor or administrator" <<'SQL'
BEGIN;
UPDATE tasks SET closed_at = now(), version = version + 1 WHERE id = :'T2';
INSERT INTO task_closures (task_id, note, actor_user_id) VALUES (:'T2', 'I give up', :'UINTERN');
COMMIT;
SQL
ok "a mentor blocks the task (approved when set), then closes it as abandoned" $APP <<'SQL'
BEGIN;
UPDATE tasks SET is_blocked = true, version = version + 1 WHERE id = :'T2';
INSERT INTO block_events (id, task_id, action, note, actor_user_id)
  VALUES ('73000000-0000-0000-0000-000000000002', :'T2', 'set', 'Product team is reconsidering the feature', :'UMENTOR');
INSERT INTO block_approvals (block_event_id, outcome, actor_user_id) VALUES ('73000000-0000-0000-0000-000000000002', 'approved', :'UMENTOR');
UPDATE tasks SET closed_at = '2000-01-01', version = version + 1 WHERE id = :'T2';
INSERT INTO task_closures (task_id, note, actor_user_id) VALUES (:'T2', 'Feature cancelled by the product team', :'UMENTOR');
COMMIT;
SQL
is "the closing time is the database's; the closure ended the open block" $APP "true|true" <<'SQL'
SELECT (closed_at > now() - interval '1 minute')::text || '|' ||
       (SELECT (ended_at IS NOT NULL)::text FROM block_intervals WHERE block_event_id = '73000000-0000-0000-0000-000000000002')
FROM tasks WHERE id = :'T2';
SQL
bad "a closed task cannot change" $APP "closed" <<'SQL'
UPDATE tasks SET title = 'Reopen?', version = version + 1 WHERE id = :'T2';
SQL

echo "== skill tags keep their history"
ok "add the SQL tag" $APP <<'SQL'
BEGIN;
UPDATE tasks SET version = version + 1 WHERE id = :'T1';
INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T1', :'TAGSQL', 'add', :'UMENTOR');
COMMIT;
SQL
bad "the same tag cannot be added twice" $APP "already has this tag" <<'SQL'
INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T1', :'TAGSQL', 'add', :'UMENTOR');
SQL
ok "remove the General tag" $APP <<SQL
BEGIN;
UPDATE tasks SET version = version + 1 WHERE id = :'T1';
INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T1', $GENERAL, 'remove', :'UMENTOR');
COMMIT;
SQL
is "current tags are SQL only, and all three tag events are kept" $APP "SQL|3" <<'SQL'
SELECT (SELECT string_agg(g.name, ',') FROM task_tags tt JOIN skill_tags g ON g.id = tt.tag_id WHERE tt.task_id = :'T1')
       || '|' || (SELECT count(*) FROM task_tag_events WHERE task_id = :'T1');
SQL
bad "the last tag cannot be removed" $APP "at least one skill tag" <<'SQL'
INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T1', :'TAGSQL', 'remove', :'UMENTOR');
SQL
bad "a retired tag cannot be added" $APP "retired" <<SQL
BEGIN;
UPDATE skill_tags SET retired_at = now() WHERE name = 'General';
INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T1', $GENERAL, 'add', :'UMENTOR');
COMMIT;
SQL

echo "== reason code versioning (DEC13)"
ok "an edit creates code set v2" $APP <<'SQL'
BEGIN;
INSERT INTO reason_code_sets (id, version, created_by) VALUES ('74000000-0000-0000-0000-000000000002', 2, :'UADMIN');
INSERT INTO reason_codes (set_id, code_key, intern_label, mentor_label, flag, needs_confirmation, position)
  SELECT '74000000-0000-0000-0000-000000000002', code_key,
         CASE WHEN intern_label = 'I missed a detail' THEN 'I overlooked something' ELSE intern_label END,
         mentor_label, flag, needs_confirmation, position
  FROM reason_codes WHERE set_id = (SELECT id FROM reason_code_sets WHERE version = 1);
COMMIT;
SQL
is "recorded reasons keep their v1 code" $APP 1 <<'SQL'
SELECT DISTINCT s.version FROM reason_records r JOIN reason_code_sets s ON s.id = r.code_set_id;
SQL
bad "a new reason cannot use an old-version code" $APP "current code set" <<'SQL'
BEGIN;
UPDATE tasks SET column_id = :'DOING', version = version + 1 WHERE id = :'T1';
INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
  VALUES ('71000000-0000-0000-0000-000000000010', :'T1', 'move', :'WV1', :'DOING', :'UINTERN');
INSERT INTO reason_records (transition_id, code_set_id, code_id)
  SELECT '71000000-0000-0000-0000-000000000010', set_id, id FROM reason_codes
  WHERE set_id = (SELECT id FROM reason_code_sets WHERE version = 1) AND intern_label = 'I missed a detail';
COMMIT;
SQL

echo "== moving the board to a new workflow version (DEC78, DEC79)"
ok "v2 drops Review and adds Testing" $APP <<'SQL'
BEGIN;
INSERT INTO workflow_versions (id, definition_id, version, created_by) VALUES (:'WV2', :'WD', 2, :'UADMIN');
INSERT INTO workflow_columns (id, version_id, column_key, name, position, is_terminal) VALUES
  (:'TODO2', :'WV2', :'K1', 'To do', 0, false), (:'DOING2', :'WV2', :'K2', 'In progress', 1, false),
  (:'TESTING2', :'WV2', :'K5', 'Testing', 2, false), (:'DONE2', :'WV2', :'K4', 'Done', 3, true);
INSERT INTO workflow_column_maps VALUES
  (:'WV1', :'TODO', :'WV2', :'TODO2'), (:'WV1', :'DOING', :'WV2', :'DOING2'),
  (:'WV1', :'REVIEW', :'WV2', :'TESTING2'), (:'WV1', :'DONE', :'WV2', :'DONE2');
COMMIT;
SQL
bad "a move cannot skip the remap" $APP "remap the task first" <<'SQL'
BEGIN;
UPDATE boards SET workflow_version_id = :'WV2' WHERE id = :'BOARD';
INSERT INTO board_version_events (board_id, workflow_version_id, actor_user_id) VALUES (:'BOARD', :'WV2', :'UADMIN');
UPDATE tasks SET workflow_version_id = :'WV2', column_id = :'DONE2', version = version + 1 WHERE id = :'T1';
INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T1', 'move', :'WV2', :'DONE2', :'UINTERN');
COMMIT;
SQL
bad "a remap must follow the map" $APP "column map" <<'SQL'
BEGIN;
UPDATE boards SET workflow_version_id = :'WV2' WHERE id = :'BOARD';
INSERT INTO board_version_events (board_id, workflow_version_id, actor_user_id) VALUES (:'BOARD', :'WV2', :'UADMIN');
UPDATE tasks SET workflow_version_id = :'WV2', column_id = :'TODO2', version = version + 1 WHERE id = :'T1';
INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T1', 'remap', :'WV2', :'TODO2', :'UADMIN');
COMMIT;
SQL
bad "a switch that leaves an open card behind is refused" $APP "not remapped" <<'SQL'
BEGIN;
UPDATE boards SET workflow_version_id = :'WV2' WHERE id = :'BOARD';
INSERT INTO board_version_events (board_id, workflow_version_id, actor_user_id) VALUES (:'BOARD', :'WV2', :'UADMIN');
COMMIT;
SQL
ok "board moves to v2; the open card is remapped Done -> Done" $APP <<'SQL'
BEGIN;
UPDATE boards SET workflow_version_id = :'WV2' WHERE id = :'BOARD';
INSERT INTO board_version_events (board_id, workflow_version_id, actor_user_id) VALUES (:'BOARD', :'WV2', :'UADMIN');
UPDATE tasks SET workflow_version_id = :'WV2', column_id = :'DONE2', version = version + 1 WHERE id = :'T1';
INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T1', 'remap', :'WV2', :'DONE2', :'UADMIN');
COMMIT;
SQL
ok "after the remap, Done -> Testing is judged in v2" $APP <<SQL
BEGIN;
UPDATE tasks SET column_id = :'TESTING2', version = version + 1 WHERE id = :'T1';
INSERT INTO transitions (id, task_id, kind, workflow_version_id, to_column_id, actor_user_id)
  VALUES ('71000000-0000-0000-0000-000000000011', :'T1', 'move', :'WV2', :'TESTING2', :'UINTERN');
INSERT INTO reason_records (transition_id, code_set_id, code_id)
  VALUES ('71000000-0000-0000-0000-000000000011', $CURSET, $(code "intern_label = 'I overlooked something'"));
COMMIT;
SQL
bad "a board cannot go back to an older version" $APP "newer workflow version" <<'SQL'
UPDATE boards SET workflow_version_id = :'WV1' WHERE id = :'BOARD';
SQL
ok "v3 is published with its map" $APP <<'SQL'
BEGIN;
INSERT INTO workflow_versions (id, definition_id, version, created_by) VALUES (:'WV3', :'WD', 3, :'UADMIN');
INSERT INTO workflow_columns (id, version_id, column_key, name, position, is_terminal) VALUES
  (:'TODO3', :'WV3', :'K1', 'To do', 0, false), (:'DOING3', :'WV3', :'K2', 'In progress', 1, false),
  (:'TESTING3', :'WV3', :'K5', 'Testing', 2, false), (:'DONE3', :'WV3', :'K4', 'Done', 3, true);
INSERT INTO workflow_column_maps VALUES
  (:'WV2', :'TODO2', :'WV3', :'TODO3'), (:'WV2', :'DOING2', :'WV3', :'DOING3'),
  (:'WV2', :'TESTING2', :'WV3', :'TESTING3'), (:'WV2', :'DONE2', :'WV3', :'DONE3');
COMMIT;
SQL
bad "a board change without its version event is refused" $APP "disagree" <<'SQL'
UPDATE boards SET workflow_version_id = :'WV3' WHERE id = :'BOARD';
SQL

echo "== settings (DEC22, DEC62)"
bad "retention cannot be zero" $APP "from 1 to 120" <<'SQL'
UPDATE settings SET value = '0', updated_by = :'UADMIN' WHERE key = 'retention.working_evidence_months';
SQL
bad "retention cannot exceed 120 months" $APP "from 1 to 120" <<'SQL'
UPDATE settings SET value = '121', updated_by = :'UADMIN' WHERE key = 'retention.review_record_months';
SQL
bad "the application cannot remove a setting" $APP "permission denied" <<'SQL'
DELETE FROM settings WHERE key = 'retention.working_evidence_months';
SQL
bad "nor can the owner" $OWN "never removed" <<'SQL'
DELETE FROM settings WHERE key = 'retention.working_evidence_months';
SQL
bad "the undo window cannot be stretched past an hour" $APP "from 0 to 3600" <<'SQL'
UPDATE settings SET value = '999999999', updated_by = :'UADMIN' WHERE key = 'undo.window_seconds';
SQL
bad "a setting change must name who made it" $APP "updated_by is required" <<'SQL'
UPDATE settings SET value = '30', updated_by = NULL WHERE key = 'undo.window_seconds';
SQL
is "the database logged the seed and both changes of the undo window" $APP "3|2" <<'SQL'
SELECT count(*) || '|' || count(actor_user_id) FROM settings_changes WHERE key = 'undo.window_seconds';
SQL
bad "the application cannot write the change log itself" $APP "permission denied" <<'SQL'
INSERT INTO settings_changes (key, new_value) VALUES ('undo.window_seconds', '5');
SQL

echo "== append-only and privileges (plan 4.6)"
bad "the application cannot update the ledger" $APP "permission denied" <<'SQL'
UPDATE transitions SET is_backward = false;
SQL
bad "the application cannot delete the ledger" $APP "permission denied" <<'SQL'
DELETE FROM reason_records;
SQL
bad "the application cannot truncate" $APP "permission denied" <<'SQL'
TRUNCATE transitions CASCADE;
SQL
bad "even the owner cannot update the ledger" $OWN "append-only" <<'SQL'
UPDATE transitions SET is_backward = false;
SQL
bad "even the owner cannot truncate" $OWN "TRUNCATE is not allowed" <<'SQL'
TRUNCATE audit_events;
SQL
bad "the application cannot create tables" $APP "permission denied" <<'SQL'
CREATE TABLE sneaky (id int);
SQL
bad "the application cannot create temporary tables" $APP "permission denied" <<'SQL'
CREATE TEMP TABLE sneaky (id int);
SQL
bad "the application cannot alter tables" $APP "must be owner" <<'SQL'
ALTER TABLE transitions DISABLE TRIGGER ALL;
SQL
bad "the application cannot read the erasure log" $APP "permission denied" <<'SQL'
SELECT count(*) FROM erasure_log;
SQL
bad "retention can only empty author links, not rewrite events" $RET "permission denied" <<'SQL'
UPDATE transitions SET is_backward = false;
SQL
bad "the backup role cannot change anything" $BAK "permission denied" <<'SQL'
DELETE FROM jobs;
SQL
ok "the application writes an audit entry; IP only on sign-in" $APP <<'SQL'
INSERT INTO audit_events (actor_user_id, action, outcome, ip) VALUES (:'UADMIN', 'auth.sign_in', 'ok', '10.0.0.5');
SQL
bad "IP is refused on other audit events (DEC71)" $APP "check constraint" <<'SQL'
INSERT INTO audit_events (actor_user_id, action, outcome, ip) VALUES (:'UADMIN', 'settings.change', 'ok', '10.0.0.5');
SQL
bad "an audit entry needs a defined action" $APP "foreign key" <<'SQL'
INSERT INTO audit_events (actor_user_id, action, outcome) VALUES (:'UADMIN', 'made.up', 'ok');
SQL
bad "a job payload cannot carry a name or an email (DEC64)" $APP "check constraint" <<'SQL'
INSERT INTO jobs (kind, payload) VALUES ('notify', '{"name": "Ali Hassan", "email": "ali@acme.test"}');
SQL
ok "a job payload of identifiers and codes is accepted" $APP <<'SQL'
INSERT INTO jobs (kind, payload) VALUES ('confirmation.reminder', '{"membership_id": "50000000-0000-0000-0000-000000000001", "attempt": 1, "ids": ["72000000-0000-0000-0000-000000000005"]}');
SQL

echo "== data inventory"
is "every table is in the data inventory" $OWN 0 <<'SQL'
SELECT count(*) FROM pg_tables t WHERE schemaname = 'public'
  AND NOT EXISTS (SELECT 1 FROM data_inventory d WHERE d.table_name = t.tablename);
SQL
is "every table refuses TRUNCATE" $OWN 0 <<'SQL'
SELECT count(*) FROM pg_tables t WHERE schemaname = 'public'
  AND NOT EXISTS (SELECT 1 FROM pg_trigger g WHERE g.tgrelid = format('%I', t.tablename)::regclass AND g.tgname = 'no_truncate');
SQL
is "every table of evidence or accounts logs its own erasures" $OWN 0 <<'SQL'
SELECT count(*) FROM data_inventory d WHERE d.retention_class IN ('working_evidence', 'review_record', 'account')
  AND NOT EXISTS (SELECT 1 FROM pg_trigger g WHERE g.tgrelid = format('%I', d.table_name)::regclass AND g.tgname = 'log_erasure');
SQL
is "every column pointing at users is a subject or an author column" $OWN 0 <<'SQL'
SELECT count(*) FROM (
  SELECT cl.relname AS tbl, a.attname AS col
  FROM pg_constraint c JOIN pg_class cl ON cl.oid = c.conrelid
  JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = ANY (c.conkey)
  WHERE c.contype = 'f' AND c.confrelid = 'users'::regclass
) f
WHERE NOT EXISTS (SELECT 1 FROM data_inventory d WHERE d.table_name = f.tbl
                  AND (d.subject_column = f.col OR f.col = ANY (d.author_columns)));
SQL
is "every column pointing at memberships is the table's subject column" $OWN 0 <<'SQL'
SELECT count(*) FROM (
  SELECT cl.relname AS tbl, a.attname AS col
  FROM pg_constraint c JOIN pg_class cl ON cl.oid = c.conrelid
  JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = ANY (c.conkey)
  WHERE c.contype = 'f' AND c.confrelid = 'memberships'::regclass
) f
WHERE NOT EXISTS (SELECT 1 FROM data_inventory d WHERE d.table_name = f.tbl AND d.subject_column = f.col);
SQL

echo "== two writers at once"
ok "a card for the other intern, with two tags" $APP <<SQL
BEGIN;
INSERT INTO tasks (id, board_id, workflow_version_id, column_id, assignee_membership_id, title, rank, created_by)
  VALUES (:'T4', :'BOARD', :'WV2', :'TODO2', :'M2', 'Design the schema', 'm', :'UMENTOR2');
INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T4', $GENERAL, 'add', :'UMENTOR2'), (:'T4', :'TAGSQL', 'add', :'UMENTOR2');
INSERT INTO task_assignments (task_id, membership_id, actor_user_id) VALUES (:'T4', :'M2', :'UMENTOR2');
INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T4', 'enter', :'WV2', :'TODO2', :'UMENTOR2');
COMMIT;
SQL
cat > /tmp/race_a.sql <<SQL
BEGIN;
INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T4', $GENERAL, 'remove', :'UMENTOR2');
SELECT pg_sleep(2);
COMMIT;
SQL
cat > /tmp/race_b.sql <<'SQL'
INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T4', :'TAGSQL', 'remove', :'UMENTOR2');
SQL
race "two people removing different tags at once cannot leave a task with none" "at least one skill tag"

cat > /tmp/race_a.sql <<'SQL'
BEGIN;
UPDATE boards SET workflow_version_id = :'WV3' WHERE id = :'BOARD';
INSERT INTO board_version_events (board_id, workflow_version_id, actor_user_id) VALUES (:'BOARD', :'WV3', :'UADMIN');
UPDATE tasks t SET workflow_version_id = :'WV3', column_id = m.to_column_id, version = t.version + 1
  FROM workflow_column_maps m
  WHERE t.board_id = :'BOARD' AND t.closed_at IS NULL
    AND m.from_version_id = :'WV2' AND m.to_version_id = :'WV3' AND m.from_column_id = t.column_id;
INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id)
  SELECT id, 'remap', :'WV3', column_id, :'UADMIN' FROM tasks WHERE board_id = :'BOARD' AND closed_at IS NULL;
SELECT pg_sleep(2);
COMMIT;
SQL
cat > /tmp/race_b.sql <<SQL
BEGIN;
INSERT INTO tasks (id, board_id, workflow_version_id, column_id, assignee_membership_id, title, rank, created_by)
  VALUES (:'T5', :'BOARD', :'WV2', :'TODO2', :'M2', 'Late card', 'x', :'UMENTOR2');
INSERT INTO task_tag_events (task_id, tag_id, action, actor_user_id) VALUES (:'T5', $GENERAL, 'add', :'UMENTOR2');
INSERT INTO task_assignments (task_id, membership_id, actor_user_id) VALUES (:'T5', :'M2', :'UMENTOR2');
INSERT INTO transitions (task_id, kind, workflow_version_id, to_column_id, actor_user_id) VALUES (:'T5', 'enter', :'WV2', :'TODO2', :'UMENTOR2');
COMMIT;
SQL
race "a card created while the board switches version cannot land on the old version" "current workflow version"
is "after the switch every open card is on v3" $APP 0 <<'SQL'
SELECT count(*) FROM tasks WHERE closed_at IS NULL AND workflow_version_id <> :'WV3';
SQL

echo "== backup and restore (DEC33)"
if "$PGBIN/pg_dump" -U $APP -d mile -Fc -f /tmp/mile_app.dump 2>/dev/null; then FAIL=$((FAIL+1)); echo "FAIL  the application role cannot take a backup"
else PASS=$((PASS+1)); echo "PASS  the application role cannot take a backup"; fi
if out=$("$PGBIN/pg_dump" -U $BAK -d mile -Fc -f /tmp/mile.dump 2>&1); then PASS=$((PASS+1)); echo "PASS  the backup role can dump the whole database"
else FAIL=$((FAIL+1)); echo "FAIL  the backup role can dump the whole database"; echo "      $out"; fi
psql -X -q -U "$PGADMIN" -d postgres -c "DROP DATABASE IF EXISTS mile_restore" -c "CREATE DATABASE mile_restore OWNER mile_migrator TEMPLATE template0" >/dev/null 2>&1
if out=$("$PGBIN/pg_restore" -U $OWN -d mile_restore --no-owner --exit-on-error /tmp/mile.dump 2>&1); then PASS=$((PASS+1)); echo "PASS  the dump restores into an empty database without error"
else FAIL=$((FAIL+1)); echo "FAIL  the dump restores into an empty database without error"; echo "      $out"; fi
COUNTS="SELECT (SELECT count(*) FROM transitions) || '|' || (SELECT count(*) FROM reason_records) || '|' || (SELECT count(*) FROM task_tag_events) || '|' || (SELECT count(*) FROM settings_changes) || '|' || (SELECT max(seq) FROM transitions)"
is "the restored database holds the same history" $OWN "$(psql -X -q -t -A -U $OWN -d mile -c "$COUNTS")" mile_restore <<SQL
$COUNTS;
SQL
out=$(psql -X -q -v ON_ERROR_STOP=1 -U $OWN -d mile_restore -c "UPDATE transitions SET is_backward = false" 2>&1)
if grep -q "append-only" <<<"$out"; then PASS=$((PASS+1)); echo "PASS  the restored database is still append-only"
else FAIL=$((FAIL+1)); echo "FAIL  the restored database is still append-only"; echo "      $out"; fi
out=$(psql -X -q -t -A -U $OWN -d mile_restore -c "SELECT count(*) FROM pg_tables t WHERE schemaname = 'public' AND NOT EXISTS (SELECT 1 FROM pg_trigger g WHERE g.tgrelid = format('%I', t.tablename)::regclass AND g.tgname = 'no_truncate')" 2>&1)
if [ "$out" = "0" ]; then PASS=$((PASS+1)); echo "PASS  the restored database still refuses TRUNCATE on every table"
else FAIL=$((FAIL+1)); echo "FAIL  the restored database still refuses TRUNCATE on every table ($out)"; fi
psql -X -q -U "$PGADMIN" -d postgres -c "DROP DATABASE IF EXISTS mile_restore" >/dev/null 2>&1

echo "== erasure of one person on request (DEC7, DEC61, DEC67), as the retention role"
bad "a user with author links cannot be deleted directly" $RET "foreign key" <<'SQL'
DELETE FROM users WHERE id = :'UMENTOR';
SQL
bad "evidence cannot be deleted without a declared erasure run" $RET "declare the erasure run" <<'SQL'
DELETE FROM membership_mentor_events WHERE membership_id = :'M1';
SQL
ok "erase intern M1 in dependency order; the database logs every row" $RET <<'SQL'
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
COMMIT;
SQL
is "nothing about the intern remains" $RET 0 <<'SQL'
SELECT (SELECT count(*) FROM memberships WHERE id = :'M1') + (SELECT count(*) FROM users WHERE id = :'UINTERN')
     + (SELECT count(*) FROM transitions WHERE subject_membership_id = :'M1')
     + (SELECT count(*) FROM task_tag_events WHERE subject_membership_id = :'M1')
     + (SELECT count(*) FROM tasks WHERE assignee_membership_id = :'M1');
SQL
is "the erasure log names every erased row, and the run is in the audit log" $RET "true|1" <<'SQL'
SELECT (count(*) > 30)::text || '|' || (SELECT count(*) FROM audit_events WHERE action = 'erasure.request' AND target_id = :'RUN')
FROM erasure_log WHERE run_id = :'RUN';
SQL
bad "nobody can delete from the erasure log, the owner included" $OWN "cannot be changed" <<'SQL'
DELETE FROM erasure_log;
SQL
is "the other intern's card and history are untouched" $RET "1|3" <<'SQL'
SELECT (SELECT count(*) FROM tasks WHERE assignee_membership_id = :'M2') || '|' || (SELECT count(*) FROM task_tag_events WHERE subject_membership_id = :'M2');
SQL
ok "a mentor can be erased once their author links are emptied" $RET <<'SQL'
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
COMMIT;
SQL
is "the departed mentor's records stay with the intern, with the author emptied" $RET "1|0|1" <<'SQL'
SELECT (SELECT count(*) || '|' || count(mentor_user_id) FROM membership_mentor_events WHERE membership_id = :'M2')
       || '|' || (SELECT count(*) FROM tasks WHERE assignee_membership_id = :'M2' AND created_by IS NULL);
SQL

echo
echo "RESULT: $PASS passed, $FAIL failed"
[ $FAIL -eq 0 ]
