package database

import "testing"

// TestIdentitySchema checks migration 0008: roles, sessions, sign-in links and
// identity-provider links. Like TestSchema it tells one story in one database.
func TestIdentitySchema(t *testing.T) {
	t.Parallel()
	s := newSchemaTest(t)
	// A hash is 32 bytes; sha256 of a word gives each test token its own.
	const session = `INSERT INTO sessions (token_hash, user_id, ip, browser) VALUES `
	const link = `INSERT INTO sign_in_links (kind, token_hash, user_id, issued_by) VALUES `
	const role = `INSERT INTO role_events (user_id, role, department_id, action, actor_user_id) VALUES `

	s.ok("organisation, department, people, cohort, board", app, seedSQL)

	s.section("roles", func() {
		s.ok("setup gives the first person all three administrator roles, with no actor (PM-5)", app, `
			BEGIN;
			UPDATE users SET password_hash = 'x' WHERE id = :'UADMIN';
			`+role+` (:'UADMIN', 'system_admin', NULL, 'add', NULL), (:'UADMIN', 'hr_admin', :'DEP', 'add', NULL),
			  (:'UADMIN', 'department_admin', :'DEP', 'add', NULL);
			COMMIT;`)
		s.refused("no one changes their own roles (rule 9)", app, "their own roles",
			role+`(:'UADMIN', 'mentor', :'DEP', 'add', :'UADMIN');`)
		s.refused("a role is not given twice", app, "already has the role",
			role+`(:'UADMIN', 'system_admin', NULL, 'add', :'UMENTOR');`)
		s.refused("a role that is not held cannot be removed", app, "does not have the role",
			role+`(:'UMENTOR', 'mentor', :'DEP', 'remove', :'UADMIN');`)
		s.refused("a department role names its department", app, "role_has_its_scope",
			role+`(:'UMENTOR', 'hr_admin', NULL, 'add', :'UADMIN');`)
		s.refused("a system administrator belongs to no department", app, "role_has_its_scope",
			role+`(:'UMENTOR', 'system_admin', :'DEP', 'add', :'UADMIN');`)
		s.refused("the intern role is never granted", app, "invalid input value for enum",
			role+`(:'UMENTOR', 'intern', :'DEP', 'add', :'UADMIN');`)
		s.ok("a role is given, removed and given again", app,
			role+`(:'UMENTOR', 'mentor', :'DEP', 'add', :'UADMIN');`+
				role+`(:'UMENTOR', 'mentor', :'DEP', 'remove', :'UADMIN');`+
				role+`(:'UMENTOR', 'mentor', :'DEP', 'add', :'UADMIN');`)
		s.returns("the view shows the roles held now, the table the history", app, "1|3", `
			SELECT (SELECT count(*) FROM user_roles WHERE user_id = :'UMENTOR'), (SELECT count(*) FROM role_events WHERE user_id = :'UMENTOR');`)
		s.refused("the application cannot rewrite the history", app, "permission denied", `DELETE FROM role_events;`)
		s.refused("nor can the owner", owner, "append-only", `UPDATE role_events SET role = 'mentor';`)
	})

	s.section("the last administrator who can sign in stays (rule 9)", func() {
		s.refused("the last HR administrator cannot be removed", app, "last hr_admin",
			role+`(:'UADMIN', 'hr_admin', :'DEP', 'remove', :'UMENTOR');`)
		s.refused("nor deactivated", app, "last", `
			UPDATE users SET state = 'deactivated', deactivated_at = now() WHERE id = :'UADMIN';`)
		s.refused("nor left without a password", app, "last", `
			UPDATE users SET password_hash = NULL WHERE id = :'UADMIN';`)
		s.ok("someone invited as HR administrator has not joined yet", app,
			role+`(:'UMENTOR', 'hr_admin', :'DEP', 'add', :'UADMIN');`)
		s.refused("so they do not count", app, "last hr_admin",
			role+`(:'UADMIN', 'hr_admin', :'DEP', 'remove', :'UMENTOR');`)
		s.ok("they join through the identity provider, and are made system administrator", app, `
			INSERT INTO user_identities (user_id, issuer, subject) VALUES (:'UMENTOR', 'https://id.acme.test', 'mona-1');`+
			role+`(:'UMENTOR', 'system_admin', NULL, 'add', :'UADMIN');`)
		s.refused("a system administrator with no password does not count (DEC23)", app, "last system_admin",
			role+`(:'UADMIN', 'system_admin', NULL, 'remove', :'UMENTOR');`)
		s.race("two HR administrators who remove each other at once cannot both succeed", "last hr_admin",
			`BEGIN; `+role+`(:'UMENTOR', 'hr_admin', :'DEP', 'remove', :'UADMIN');`,
			role+`(:'UADMIN', 'hr_admin', :'DEP', 'remove', :'UMENTOR');`)
		s.returns("one HR administrator is left", app, "1", `SELECT administrators_who_can_sign_in('hr_admin');`)
	})

	s.section("identity-provider links", func() {
		s.refused("one provider account signs in one person", app, "duplicate key", `
			INSERT INTO user_identities (user_id, issuer, subject) VALUES (:'UMENTOR2', 'https://id.acme.test', 'mona-1');`)
		s.refused("one person has one account at a provider", app, "duplicate key", `
			INSERT INTO user_identities (user_id, issuer, subject) VALUES (:'UMENTOR', 'https://id.acme.test', 'mona-2');`)
	})

	s.section("sessions (DEC65, DEC71)", func() {
		s.refused("a token that is not a hash is refused", app, "check constraint",
			session+`('short', :'UINTERN', '10.0.0.5', 'Firefox on Windows');`)
		s.returns("the database sets the times, whatever the application sends", app, "12:00:00|t", `
			INSERT INTO sessions (token_hash, user_id, created_at, expires_at)
			  VALUES (sha256('one'), :'UINTERN', '2000-01-01', '2100-01-01')
			  RETURNING expires_at - created_at, created_at > now() - interval '1 minute';`)
		s.ok("a second browser, after the lifetime changed", app, `
			UPDATE settings SET value = '2', updated_by = :'UADMIN' WHERE key = 'session.lifetime_hours';`+
			session+`(sha256('two'), :'UINTERN', '10.0.0.5', 'Firefox on Windows');`)
		s.returns("the change counts from the next sign-in", app, "12:00:00\n02:00:00", `
			SELECT expires_at - created_at FROM sessions ORDER BY created_at;`)
		s.refused("a session is never extended", app, "permission denied", `UPDATE sessions SET expires_at = now() + interval '1 year';`)
		s.refused("no lifetime longer than a week", app, "whole number", `
			UPDATE settings SET value = '169', updated_by = :'UADMIN' WHERE key = 'session.lifetime_hours';`)
	})

	s.section("invitation and reset links", func() {
		s.returns("an invitation lasts seven days", app, "7 days", link+`('invitation', sha256('invite'), :'UINTERN', :'UADMIN') RETURNING expires_at - created_at;`)
		s.returns("a new one replaces it", app, "1|t", link+`('invitation', sha256('invite-2'), :'UINTERN', :'UADMIN');
			SELECT count(*), bool_and(token_hash = sha256('invite-2')) FROM sign_in_links WHERE user_id = :'UINTERN';`)
		s.returns("a reset link lasts 24 hours", app, "1 day", link+`('password_reset', sha256('reset'), :'UADMIN', NULL) RETURNING expires_at - created_at;`)
		s.refused("someone who has joined cannot be invited again", app, "already joined", link+`('invitation', sha256('again'), :'UADMIN', NULL);`)
		s.returns("a link works once", app, "", `
			DELETE FROM sign_in_links WHERE token_hash = sha256('reset') RETURNING user_id;
			DELETE FROM sign_in_links WHERE token_hash = sha256('reset') RETURNING user_id;`)
	})

	s.section("deactivation ends access at once", func() {
		s.ok("the intern is deactivated", app, `
			UPDATE users SET state = 'deactivated', deactivated_at = now() WHERE id = :'UINTERN';`)
		s.returns("their sessions and their link are gone", app, "0|0", `
			SELECT (SELECT count(*) FROM sessions WHERE user_id = :'UINTERN'), (SELECT count(*) FROM sign_in_links WHERE user_id = :'UINTERN');`)
		s.refused("no new session", app, "deactivated", session+`(sha256('three'), :'UINTERN', NULL, NULL);`)
		s.refused("no new link", app, "deactivated", link+`('invitation', sha256('late'), :'UINTERN', :'UADMIN');`)
		s.race("a sign-in that meets a deactivation is refused", "deactivated",
			`BEGIN; UPDATE users SET state = 'deactivated', deactivated_at = now() WHERE id = :'UINTERN2';`,
			session+`(sha256('four'), :'UINTERN2', NULL, NULL);`)
	})

	s.section("erasure", func() {
		s.ok("the mentor has a session, and issued a link", app,
			session+`(sha256('five'), :'UMENTOR', NULL, NULL);`+link+`('invitation', sha256('six'), :'UMENTOR2', :'UMENTOR');`)
		s.refused("roles are not deleted without a declared run", retention, "declare the erasure run", `
			DELETE FROM role_events WHERE user_id = :'UMENTOR';`)
		s.ok("erase the mentor's account", retention, `
			BEGIN;
			SELECT set_config('mile.erasure_run', :'RUN', true), set_config('mile.erasure_cause', 'expiry', true);
			DELETE FROM role_events WHERE user_id = :'UMENTOR';
			DELETE FROM user_identities WHERE user_id = :'UMENTOR';
			UPDATE role_events SET actor_user_id = NULL WHERE actor_user_id = :'UMENTOR';
			UPDATE sign_in_links SET issued_by = NULL WHERE issued_by = :'UMENTOR';
			UPDATE membership_mentor_events SET mentor_user_id = NULL WHERE mentor_user_id = :'UMENTOR';
			DELETE FROM users WHERE id = :'UMENTOR';
			COMMIT;`)
		s.returns("the session went with the account, and the link stays without its author", retention, "0|1|0", `
			SELECT (SELECT count(*) FROM sessions WHERE token_hash = sha256('five')), count(*), count(issued_by)
			FROM sign_in_links WHERE user_id = :'UMENTOR2';`)
		s.returns("every erased role and identity is in the log", retention, "role_events|6\nuser_identities|1\nusers|1", `
			SELECT table_name, count(*) FROM erasure_log GROUP BY table_name ORDER BY table_name;`)
	})
}
