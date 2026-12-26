-- 0007 Append-only guards and grants for the runtime, retention and backup roles (plan 4.6, Phase 2).
-- The application role owns nothing and has no CREATE on the schema, so it can run no DDL,
-- and it cannot TRUNCATE, UPDATE or DELETE ledger rows. Only the retention role deletes evidence.
-- The backup role reads everything and changes nothing.
--
-- Every later migration that adds a table calls add_no_truncate, calls make_append_only for an event table,
-- adds its grants and adds its data_inventory row. The schema tests fail if one is forgotten.

-------------------------------------------------------------------------------------------- append-only
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY[
    'membership_mentor_events', 'workflow_versions', 'workflow_columns', 'workflow_column_maps',
    'board_version_events', 'reason_code_sets', 'reason_codes', 'task_tag_events', 'task_edits',
    'task_assignments', 'transitions', 'reason_records', 'reason_confirmations', 'transition_undos',
    'block_events', 'block_approvals', 'scope_changes', 'task_closures', 'settings_changes', 'audit_events']
  LOOP
    PERFORM make_append_only(t::regclass);
  END LOOP;
END $$;

CREATE TRIGGER erasure_log_fixed BEFORE UPDATE OR DELETE ON erasure_log
  FOR EACH ROW EXECUTE FUNCTION forbid_always();
-- The migration history is written once per migration and never changed, by its owner either.
CREATE TRIGGER migrations_fixed BEFORE UPDATE OR DELETE ON schema_migrations
  FOR EACH ROW EXECUTE FUNCTION forbid_always();

-- Every delete of evidence or of an account writes its own erasure-log entry (log_erasure in 0006).
DO $$
DECLARE r record;
BEGIN
  FOR r IN SELECT * FROM (VALUES
      ('users', 'id'), ('memberships', 'id'), ('membership_mentor_events', 'id'), ('tasks', 'id'),
      ('task_tag_events', 'id'), ('task_edits', 'id'), ('task_assignments', 'id'), ('transitions', 'id'),
      ('reason_records', 'id'), ('reason_confirmations', 'id'), ('transition_undos', 'undone_transition_id'),
      ('block_events', 'id'), ('block_approvals', 'block_event_id'), ('scope_changes', 'id'),
      ('task_closures', 'task_id')) AS v (tbl, pk)
  LOOP
    EXECUTE format('CREATE TRIGGER log_erasure AFTER DELETE ON %I FOR EACH ROW EXECUTE FUNCTION log_erasure(%L)', r.tbl, r.pk);
  END LOOP;
END $$;

-- TRUNCATE is refused on every table, whoever runs it.
DO $$
DECLARE t text;
BEGIN
  FOR t IN SELECT tablename FROM pg_tables WHERE schemaname = 'public' LOOP
    PERFORM add_no_truncate(format('%I', t)::regclass);
  END LOOP;
END $$;

----------------------------------------------------------------------------------------- runtime grants
DO $$
DECLARE t text;
BEGIN
  FOR t IN SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND tablename <> 'erasure_log' LOOP
    EXECUTE format('GRANT SELECT ON %I TO mile_runtime', t);
  END LOOP;
END $$;
GRANT SELECT ON membership_mentors_current, reason_code_set_current, task_tags, block_intervals, reason_status TO mile_runtime;

GRANT INSERT ON
  installation, organisations, departments, users, cohorts, cohort_checkpoints, memberships, membership_mentor_events,
  workflow_definitions, workflow_versions, workflow_columns, workflow_column_maps, boards, board_version_events,
  reason_code_sets, reason_codes, skill_tags, tasks, task_tag_events, task_edits, task_assignments, transitions,
  reason_records, reason_confirmations, transition_undos, block_events, block_approvals, scope_changes, task_closures,
  settings, audit_events, jobs, outbox_messages, idempotency_keys
TO mile_runtime;

GRANT UPDATE (time_zone, working_days, key_check) ON installation TO mile_runtime;
GRANT UPDATE (name) ON organisations, departments, workflow_definitions TO mile_runtime;
GRANT UPDATE (display_name, email, password_hash, state, deactivated_at) ON users TO mile_runtime;
GRANT UPDATE (name, starts_on, ends_on) ON cohorts TO mile_runtime;
GRANT UPDATE (left_on) ON memberships TO mile_runtime;
GRANT UPDATE (workflow_version_id) ON boards TO mile_runtime;
GRANT UPDATE (name, retired_at) ON skill_tags TO mile_runtime;
GRANT UPDATE (workflow_version_id, column_id, assignee_membership_id, title, description, external_ref,
              time_allowance_minutes, rank, is_blocked, version, closed_at) ON tasks TO mile_runtime;
GRANT UPDATE (value, secret, updated_by, updated_at) ON settings TO mile_runtime;
GRANT UPDATE (state, run_at, attempts, lease_until, last_error_code, finished_at, payload) ON jobs TO mile_runtime;
GRANT UPDATE (state, available_at, attempts, lease_until, last_error_code, delivered_at) ON outbox_messages TO mile_runtime;

GRANT DELETE ON cohort_checkpoints, jobs, outbox_messages, idempotency_keys TO mile_runtime;

--------------------------------------------------------------------------------------- retention grants
DO $$
DECLARE t text;
BEGIN
  FOR t IN SELECT tablename FROM pg_tables WHERE schemaname = 'public' LOOP
    EXECUTE format('GRANT SELECT ON %I TO mile_retention', t);
  END LOOP;
END $$;
GRANT SELECT ON membership_mentors_current, reason_code_set_current, task_tags, block_intervals, reason_status TO mile_retention;

-- The retention process writes its own trail: the erasure log, and the audit entry for each run or request.
GRANT INSERT ON erasure_log, audit_events TO mile_retention;

GRANT DELETE ON
  users, memberships, membership_mentor_events, tasks, task_tag_events, task_edits, task_assignments, transitions,
  reason_records, reason_confirmations, transition_undos, block_events, block_approvals, scope_changes, task_closures,
  audit_events, jobs, outbox_messages, idempotency_keys
TO mile_retention;

-- Emptying author links when a person is erased (DEC61); nothing else can be updated.
GRANT UPDATE (created_by)                     ON cohorts, workflow_versions, reason_code_sets, tasks TO mile_retention;
GRANT UPDATE (mentor_user_id, actor_user_id)  ON membership_mentor_events TO mile_retention;
GRANT UPDATE (actor_user_id) ON board_version_events, task_tag_events, task_edits, task_assignments, transitions,
  reason_records, reason_confirmations, block_events, block_approvals, scope_changes, task_closures,
  settings_changes, audit_events
TO mile_retention;
GRANT UPDATE (updated_by) ON settings TO mile_retention;
GRANT UPDATE (state) ON jobs, outbox_messages TO mile_retention;

------------------------------------------------------------------------------------------ backup grants
-- pg_dump needs to read every table and every sequence, and nothing more.
GRANT SELECT ON ALL TABLES IN SCHEMA public TO mile_backup;
GRANT SELECT ON ALL SEQUENCES IN SCHEMA public TO mile_backup;
