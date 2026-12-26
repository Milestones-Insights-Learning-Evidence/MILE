-- Development only. Drops what 0001 created.
DROP TABLE IF EXISTS schema_migrations;
DROP FUNCTION IF EXISTS make_append_only(regclass), add_no_truncate(regclass), forbid_truncate(), forbid_always(),
  forbid_change(), stamp_created(), set_db_time(), is_retention();
DROP TYPE IF EXISTS erasure_cause, job_state, approval_outcome, block_action, transition_kind,
  confirmation_outcome, reason_list, reason_flag, tag_action, mentor_action, account_state, retention_class;
