-- 0008 Roles, identity-provider links, sessions, and invitation and reset links (plan Phase 3, section 6.6).
-- Tokens are stored as SHA-256 hashes only (DEC65). The database clock decides when a session or a link ends.

-- The roles a person can be given (docs/permissions.md section 2). The intern role is not one of them: it comes
-- from a cohort membership.
CREATE TYPE granted_role      AS ENUM ('mentor', 'department_admin', 'hr_admin', 'system_admin');
CREATE TYPE role_action       AS ENUM ('add', 'remove');
CREATE TYPE sign_in_link_kind AS ENUM ('invitation', 'password_reset');

------------------------------------------------------------------------------------------------------ roles
-- Who holds which role, with history. Append-only; the current roles are the view user_roles.
-- actor_user_id is empty when the server itself acted: first-run setup, or the recovery command (PM-5).
CREATE TABLE role_events (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  seq            bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
  user_id        uuid NOT NULL REFERENCES users,
  role           granted_role NOT NULL,
  department_id  uuid REFERENCES departments,
  action         role_action NOT NULL,
  actor_user_id  uuid REFERENCES users,
  occurred_at    timestamptz NOT NULL DEFAULT now(),
  -- Only the system administrator's role covers the whole installation.
  CONSTRAINT role_has_its_scope CHECK ((role = 'system_admin') = (department_id IS NULL))
);
CREATE INDEX role_events_user ON role_events (user_id, seq);
CREATE INDEX role_events_actor ON role_events (actor_user_id);

CREATE VIEW user_roles AS
SELECT user_id, role, department_id, occurred_at AS since
FROM (
  SELECT DISTINCT ON (user_id, role, department_id) user_id, role, department_id, action, occurred_at
  FROM role_events
  ORDER BY user_id, role, department_id, seq DESC
) latest
WHERE action = 'add';

CREATE FUNCTION check_role_event() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE held boolean;
BEGIN
  IF NEW.actor_user_id = NEW.user_id THEN
    RAISE EXCEPTION 'no one changes their own roles' USING ERRCODE = 'check_violation';
  END IF;
  PERFORM 1 FROM users WHERE id = NEW.user_id FOR NO KEY UPDATE;   -- one change at a time
  held := EXISTS (SELECT 1 FROM user_roles WHERE user_id = NEW.user_id AND role = NEW.role
                  AND department_id IS NOT DISTINCT FROM NEW.department_id);
  IF NEW.action = 'add' AND held THEN
    RAISE EXCEPTION 'this person already has the role' USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.action = 'remove' AND NOT held THEN
    RAISE EXCEPTION 'this person does not have the role' USING ERRCODE = 'check_violation';
  END IF;
  NEW.occurred_at := clock_timestamp();
  RETURN NEW;
END $$;
CREATE TRIGGER role_events_check BEFORE INSERT ON role_events FOR EACH ROW EXECUTE FUNCTION check_role_event();

--------------------------------------------------------------------------------------- identity-provider links
-- The provider's own identifier for a person; no tokens are kept (DEC59).
CREATE TABLE user_identities (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id    uuid NOT NULL REFERENCES users,
  issuer     text NOT NULL CHECK (length(issuer) BETWEEN 1 AND 500),
  subject    text NOT NULL CHECK (length(subject) BETWEEN 1 AND 255),
  linked_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (issuer, subject),
  UNIQUE (user_id, issuer)
);

--------------------------------------------------------------------------------------------- the last administrator
-- Someone who can still sign in must hold each of these two roles (docs/permissions.md rule 9). An invited person
-- who has not joined yet does not count. A system administrator must have a password, because the local sign-in
-- has to work when the identity provider does not (DEC23).
CREATE FUNCTION administrators_who_can_sign_in(p_role granted_role) RETURNS bigint LANGUAGE sql STABLE AS $$
  SELECT count(DISTINCT u.id)
  FROM user_roles r JOIN users u ON u.id = r.user_id
  WHERE r.role = p_role AND u.state = 'active'
    AND (u.password_hash IS NOT NULL
         OR (p_role <> 'system_admin' AND EXISTS (SELECT 1 FROM user_identities i WHERE i.user_id = u.id)))
$$;

-- The lock makes two administrators who remove each other at the same moment take turns, so the second sees
-- what the first did.
CREATE FUNCTION keep_an_administrator(p_role granted_role) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  PERFORM 1 FROM installation FOR NO KEY UPDATE;
  IF administrators_who_can_sign_in(p_role) = 0 THEN
    RAISE EXCEPTION 'this is the last % who can sign in', p_role USING ERRCODE = 'check_violation';
  END IF;
END $$;

CREATE FUNCTION check_role_removal() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  PERFORM keep_an_administrator(NEW.role);
  RETURN NULL;
END $$;
CREATE TRIGGER role_events_last_administrator AFTER INSERT ON role_events FOR EACH ROW
  WHEN (NEW.action = 'remove' AND NEW.role IN ('hr_admin', 'system_admin'))
  EXECUTE FUNCTION check_role_removal();

CREATE FUNCTION check_account_loss() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE r granted_role;
BEGIN
  FOR r IN SELECT DISTINCT role FROM user_roles WHERE user_id = NEW.id AND role IN ('hr_admin', 'system_admin') ORDER BY role LOOP
    PERFORM keep_an_administrator(r);
  END LOOP;
  RETURN NULL;
END $$;
CREATE TRIGGER users_last_administrator AFTER UPDATE OF state, password_hash ON users FOR EACH ROW
  WHEN ((OLD.state = 'active' AND NEW.state <> 'active') OR (OLD.password_hash IS NOT NULL AND NEW.password_hash IS NULL))
  EXECUTE FUNCTION check_account_loss();

--------------------------------------------------------------------------------------------------- sessions
INSERT INTO setting_limits (key, min_value, max_value) VALUES ('session.lifetime_hours', 1, 168);
INSERT INTO settings (key, value) VALUES ('session.lifetime_hours', '12');

-- One signed-in browser. Signing out deletes the row. A session ends at a fixed time and is never extended:
-- extending it would record when the person was last active, which MILE does not keep (DEC71).
CREATE TABLE sessions (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  token_hash  bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
  user_id     uuid NOT NULL REFERENCES users ON DELETE CASCADE,
  ip          inet,                                               -- DEC71
  browser     text CHECK (length(browser) BETWEEN 1 AND 100),     -- such as "Firefox on Windows"
  created_at  timestamptz NOT NULL,                               -- set by trigger, like expires_at
  expires_at  timestamptz NOT NULL
);
CREATE INDEX sessions_user ON sessions (user_id);
CREATE INDEX sessions_expiry ON sessions (expires_at);

-- The lock on the account closes a gap: without it, a sign-in that started just before a deactivation could
-- commit just after it and leave a working session.
CREATE FUNCTION start_session() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE s account_state;
BEGIN
  SELECT state INTO s FROM users WHERE id = NEW.user_id FOR SHARE;
  IF s = 'deactivated' THEN
    RAISE EXCEPTION 'the account is deactivated' USING ERRCODE = 'check_violation';
  END IF;
  NEW.created_at := clock_timestamp();
  NEW.expires_at := NEW.created_at + make_interval(hours =>
    (SELECT (value #>> '{}')::integer FROM settings WHERE key = 'session.lifetime_hours'));
  RETURN NEW;
END $$;
CREATE TRIGGER sessions_start BEFORE INSERT ON sessions FOR EACH ROW EXECUTE FUNCTION start_session();

----------------------------------------------------------------------------------- invitation and reset links
-- A link works once: using it deletes the row. Each person has at most one, and a new one replaces it.
-- issued_by is empty when the person asked for a reset by email, or when the server issued the link.
CREATE TABLE sign_in_links (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  kind        sign_in_link_kind NOT NULL,
  token_hash  bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
  user_id     uuid NOT NULL UNIQUE REFERENCES users ON DELETE CASCADE,
  issued_by   uuid REFERENCES users,
  created_at  timestamptz NOT NULL,                               -- set by trigger, like expires_at
  expires_at  timestamptz NOT NULL
);
CREATE INDEX sign_in_links_issuer ON sign_in_links (issued_by);
CREATE INDEX sign_in_links_expiry ON sign_in_links (expires_at);

CREATE FUNCTION issue_sign_in_link() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE u users%ROWTYPE;
BEGIN
  SELECT * INTO u FROM users WHERE id = NEW.user_id FOR NO KEY UPDATE;
  IF u.state = 'deactivated' THEN
    RAISE EXCEPTION 'the account is deactivated' USING ERRCODE = 'check_violation';
  END IF;
  -- Otherwise an invitation would be a password reset that lasts seven days.
  IF NEW.kind = 'invitation' AND u.password_hash IS NOT NULL THEN
    RAISE EXCEPTION 'this person has already joined' USING ERRCODE = 'check_violation';
  END IF;
  DELETE FROM sign_in_links WHERE user_id = NEW.user_id;
  NEW.created_at := clock_timestamp();
  NEW.expires_at := NEW.created_at + CASE NEW.kind WHEN 'invitation' THEN interval '168 hours' ELSE interval '24 hours' END;
  RETURN NEW;
END $$;
CREATE TRIGGER sign_in_links_issue BEFORE INSERT ON sign_in_links FOR EACH ROW EXECUTE FUNCTION issue_sign_in_link();

-- Deactivating an account ends its sessions and its unused link in the same transaction.
CREATE FUNCTION end_access() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  DELETE FROM sessions WHERE user_id = NEW.id;
  DELETE FROM sign_in_links WHERE user_id = NEW.id;
  RETURN NULL;
END $$;
CREATE TRIGGER users_end_access AFTER UPDATE OF state ON users FOR EACH ROW
  WHEN (NEW.state = 'deactivated') EXECUTE FUNCTION end_access();

------------------------------------------------------------------------------------- audit, guards and grants
INSERT INTO audit_actions (action, phase, description) VALUES
  ('auth.password_change',   3, 'A person changed their own password'),
  ('installation.setup',     3, 'The installation set up with its first administrator'),
  ('account.recover_admin',  3, 'An HR administrator appointed with the recovery command on the server');

SELECT make_append_only('role_events');
SELECT add_no_truncate(t) FROM unnest(ARRAY['role_events', 'user_identities', 'sessions', 'sign_in_links']::regclass[]) t;
CREATE TRIGGER log_erasure AFTER DELETE ON role_events     FOR EACH ROW EXECUTE FUNCTION log_erasure('id');
CREATE TRIGGER log_erasure AFTER DELETE ON user_identities FOR EACH ROW EXECUTE FUNCTION log_erasure('id');

GRANT SELECT ON role_events, user_roles, user_identities, sessions, sign_in_links TO mile_runtime, mile_retention, mile_backup;
GRANT SELECT ON SEQUENCE role_events_seq_seq TO mile_backup;

-- No UPDATE for the application: a session or a link is replaced, never changed or extended.
GRANT INSERT ON role_events, user_identities, sessions, sign_in_links TO mile_runtime;
GRANT DELETE ON sessions, sign_in_links TO mile_runtime;

GRANT DELETE ON role_events, user_identities, sessions, sign_in_links TO mile_retention;
GRANT UPDATE (actor_user_id) ON role_events TO mile_retention;
GRANT UPDATE (issued_by) ON sign_in_links TO mile_retention;

INSERT INTO data_inventory (table_name, subject_column, author_columns, retention_class, erasure_step, phase, note) VALUES
  ('role_events',     'user_id', '{actor_user_id}', 'account',     8,    3, 'before the account; the current roles are the view user_roles'),
  ('user_identities', 'user_id', '{}',              'account',     8,    3, 'before the account; the provider''s subject, no tokens'),
  ('sessions',        'user_id', '{}',              'operational', NULL, 3, 'hashed token; deleted at sign-out, or within 24 hours of expiry'),
  ('sign_in_links',   'user_id', '{issued_by}',     'operational', NULL, 3, 'hashed token; invitations 7 days, reset links 24 hours; deleted when used');
