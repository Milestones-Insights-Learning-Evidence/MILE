-- Development only.
DROP TABLE IF EXISTS data_inventory, idempotency_keys, outbox_messages, jobs, erasure_log, audit_events, audit_actions,
  settings_changes, setting_limits, settings;
DROP FUNCTION IF EXISTS is_id_payload(jsonb), log_erasure(), log_setting_change(), check_setting();
