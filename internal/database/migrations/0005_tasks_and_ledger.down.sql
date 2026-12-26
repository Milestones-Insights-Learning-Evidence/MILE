-- Development only.
DROP VIEW IF EXISTS reason_status, block_intervals, task_tags;
DROP TABLE IF EXISTS task_closures, scope_changes, block_approvals, block_events, transition_undos,
  reason_confirmations, reason_records, transitions, task_assignments, task_edits, task_tag_events, tasks, skill_tags;
DROP TRIGGER IF EXISTS departments_seed_general_tag ON departments;
DROP FUNCTION IF EXISTS check_task_change_recorded(), fill_task_event(), check_block_set_approved(),
  check_block_approval(), fill_block_event(), check_transition_complete(), check_undo(), check_reason_confirmation(),
  fill_reason_record(), fill_transition(), fill_task_assignment(), check_task_keeps_tag(), fill_task_tag_event(),
  check_task(), seed_general_tag();
