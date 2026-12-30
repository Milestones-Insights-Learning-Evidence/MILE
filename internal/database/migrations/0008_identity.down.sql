-- Development only. The settings change log keeps the entry for the setting this removes.
DELETE FROM data_inventory WHERE table_name IN ('role_events', 'user_identities', 'sessions', 'sign_in_links');
DELETE FROM audit_actions WHERE action IN ('auth.password_change', 'installation.setup', 'account.recover_admin');
ALTER TABLE settings DISABLE TRIGGER settings_check;
DELETE FROM settings WHERE key = 'session.lifetime_hours';
ALTER TABLE settings ENABLE TRIGGER settings_check;
DELETE FROM setting_limits WHERE key = 'session.lifetime_hours';
DROP TRIGGER users_end_access ON users;
DROP TRIGGER users_last_administrator ON users;
DROP VIEW user_roles;
DROP TABLE sign_in_links, sessions, user_identities, role_events;
DROP FUNCTION end_access(), issue_sign_in_link(), start_session(), check_account_loss(), check_role_removal(),
  keep_an_administrator(granted_role), administrators_who_can_sign_in(granted_role), check_role_event();
DROP TYPE sign_in_link_kind, role_action, granted_role;
