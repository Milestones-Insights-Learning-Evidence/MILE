-- 0006 Settings and their change log, audit log, erasure log, background work, idempotency keys,
-- and the data inventory that the retention process and the tests read.

--------------------------------------------------------------------------------------------------- settings
-- A secret goes in `secret`, encrypted with a key derived from the master key (ADR-08).
CREATE TABLE settings (
  key         text PRIMARY KEY CHECK (key ~ '^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$'),
  value       jsonb,
  secret      bytea,
  updated_by  uuid REFERENCES users,
  updated_at  timestamptz NOT NULL DEFAULT now(),
  CHECK (value IS NOT NULL OR secret IS NOT NULL)
);

-- Limits for numeric settings. Retention is always finite (DEC22, DEC62); the other limits keep a
-- setting from switching a rule off, such as an undo window of many years (O64).
CREATE TABLE setting_limits (
  key        text PRIMARY KEY,
  min_value  numeric NOT NULL,
  max_value  numeric NOT NULL,
  CHECK (min_value <= max_value)
);
INSERT INTO setting_limits (key, min_value, max_value) VALUES
  ('undo.window_seconds',                   0,  3600),
  ('idempotency.ttl_hours',                 1,  168),
  ('confirmation.reminder_working_days',    1,  30),
  ('confirmation.admin_after_working_days', 1,  60),
  ('sla.sweep_minutes',                     1,  1440),
  ('retention.working_evidence_months',     1,  120),
  ('retention.review_record_months',        1,  120),
  ('retention.mentor_account_months',       1,  120),
  ('audit.retention_months',                12, 120),
  ('backup.lifetime_days',                  1,  365);

-- Settings change log (DEC22): written by the database itself on every change, so it cannot be skipped.
-- It is permanent and never holds a secret (ADR-08 section 4).
CREATE TABLE settings_changes (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  seq             bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
  key             text NOT NULL,
  old_value       jsonb,
  new_value       jsonb,
  secret_changed  boolean NOT NULL DEFAULT false,
  actor_user_id   uuid REFERENCES users,            -- NULL for values seeded by a migration
  occurred_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX settings_changes_actor ON settings_changes (actor_user_id);
CREATE TRIGGER settings_changes_time BEFORE INSERT ON settings_changes FOR EACH ROW EXECUTE FUNCTION set_db_time();

CREATE FUNCTION check_setting() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  lim setting_limits%ROWTYPE;
  n   numeric;
BEGIN
  IF TG_OP = 'DELETE' THEN
    RAISE EXCEPTION 'settings are changed, never removed' USING ERRCODE = 'check_violation';
  END IF;
  IF TG_OP = 'UPDATE' THEN
    IF is_retention() THEN RETURN NEW; END IF;      -- emptying updated_by (DEC61)
    IF NEW.key <> OLD.key THEN
      RAISE EXCEPTION 'a setting cannot be renamed' USING ERRCODE = 'check_violation';
    END IF;
  END IF;
  SELECT * INTO lim FROM setting_limits WHERE key = NEW.key;
  IF FOUND THEN
    IF NEW.value IS NULL OR jsonb_typeof(NEW.value) <> 'number' THEN
      RAISE EXCEPTION '% must be a number', NEW.key USING ERRCODE = 'check_violation';
    END IF;
    n := (NEW.value #>> '{}')::numeric;
    IF n <> trunc(n) OR n < lim.min_value OR n > lim.max_value THEN
      RAISE EXCEPTION '% must be a whole number from % to %', NEW.key, lim.min_value, lim.max_value
        USING ERRCODE = 'check_violation';
    END IF;
  END IF;
  IF NEW.updated_by IS NULL AND pg_has_role(current_user, 'mile_runtime', 'MEMBER') THEN
    RAISE EXCEPTION 'updated_by is required' USING ERRCODE = 'not_null_violation';
  END IF;
  NEW.updated_at := clock_timestamp();
  RETURN NEW;
END $$;
CREATE TRIGGER settings_check BEFORE INSERT OR UPDATE OR DELETE ON settings
  FOR EACH ROW EXECUTE FUNCTION check_setting();

-- Runs with the owner's rights so that the application role needs no INSERT on the log and cannot forge entries.
CREATE FUNCTION log_setting_change() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF TG_OP = 'UPDATE' AND NEW.value IS NOT DISTINCT FROM OLD.value AND NEW.secret IS NOT DISTINCT FROM OLD.secret THEN
    RETURN NULL;
  END IF;
  INSERT INTO settings_changes (key, old_value, new_value, secret_changed, actor_user_id)
  VALUES (NEW.key,
          CASE WHEN TG_OP = 'UPDATE' THEN OLD.value END,
          NEW.value,
          CASE WHEN TG_OP = 'UPDATE' THEN NEW.secret IS DISTINCT FROM OLD.secret ELSE NEW.secret IS NOT NULL END,
          NEW.updated_by);
  RETURN NULL;
END $$;
CREATE TRIGGER settings_log AFTER INSERT OR UPDATE ON settings FOR EACH ROW EXECUTE FUNCTION log_setting_change();

-- Seeded defaults, each from a decision.
INSERT INTO settings (key, value) VALUES
  ('undo.window_seconds',                   '60'),         -- DEC39
  ('idempotency.ttl_hours',                 '24'),         -- plan 5.1
  ('confirmation.reminder_working_days',    '2'),          -- DEC53
  ('confirmation.admin_after_working_days', '5'),          -- DEC53
  ('sla.sweep_minutes',                     '15'),         -- D11
  ('cohort.default_checkpoint_days',        '[30, 60, 90]'), -- DEC55
  ('retention.working_evidence_months',     '12'),         -- DEC62
  ('retention.review_record_months',        '12'),         -- O59
  ('retention.mentor_account_months',       '12'),         -- DEC62
  ('audit.retention_months',                '12'),         -- DEC57
  ('backup.lifetime_days',                  '30');         -- DEC33

-------------------------------------------------------------------------------------------------- audit log
-- The audited events, as data (plan Phase 2: "define the audited events"). Later migrations add rows.
CREATE TABLE audit_actions (
  action       text PRIMARY KEY CHECK (action ~ '^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$'),
  phase        integer NOT NULL,
  description  text NOT NULL
);
INSERT INTO audit_actions (action, phase, description) VALUES
  ('auth.sign_in',          3, 'A sign-in attempt; the outcome says whether it succeeded'),
  ('auth.sign_out',         3, 'A sign-out, or a session revoked by an administrator'),
  ('auth.password_reset',   3, 'A password-reset link issued or used'),
  ('account.invite',        3, 'An invitation link issued'),
  ('account.deactivate',    3, 'An account deactivated or reactivated'),
  ('account.role_change',   3, 'A role granted or removed'),
  ('membership.change',     2, 'A membership created or ended, or its mentors changed'),
  ('settings.change',       2, 'A setting changed (the value is in the settings change log)'),
  ('code_set.publish',      2, 'A new reason code set version published'),
  ('workflow.publish',      2, 'A new workflow version published or a board moved to it'),
  ('export.data',           6, 'A CSV or JSON export downloaded'),
  ('export.person',         7, 'Everything held about one person exported'),
  ('erasure.expiry_run',    7, 'A retention run erased expired records'),
  ('erasure.request',       7, 'One person erased on request'),
  ('legal_hold.place',      7, 'A legal hold placed'),
  ('legal_hold.lift',       7, 'A legal hold lifted'),
  ('notebook.override',     6, 'An administrator opened a private notebook'),
  ('backup.run',            7, 'A backup written or pruned'),
  ('backup.restore',        7, 'A backup restored and reconciled');

-- Identifiers and codes only (DEC64); 12 months in Community (DEC57).
-- The IP address is kept on sign-in events only (DEC71).
CREATE TABLE audit_events (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  seq            bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
  occurred_at    timestamptz NOT NULL DEFAULT now(),
  actor_user_id  uuid REFERENCES users,
  action         text NOT NULL REFERENCES audit_actions,
  target_kind    text CHECK (target_kind ~ '^[a-z][a-z0-9_]*$'),
  target_id      uuid,
  target_code    text CHECK (target_code ~ '^[a-z0-9_.]{1,100}$'),   -- for targets without an id, such as a setting key
  outcome        text NOT NULL CHECK (outcome IN ('ok', 'denied', 'failed')),
  ip             inet,
  CHECK (ip IS NULL OR action LIKE 'auth.%')
);
CREATE INDEX audit_events_time ON audit_events (occurred_at);
CREATE INDEX audit_events_actor ON audit_events (actor_user_id);
CREATE TRIGGER audit_events_time BEFORE INSERT ON audit_events FOR EACH ROW EXECUTE FUNCTION set_db_time();

------------------------------------------------------------------------------------------------ erasure log
-- Identifiers and times only (plan 4.4, DEC60). Written by the retention role, never changed by anyone.
-- A restore replays every entry in id order; identifiers are never reused, so a replay is always safe (O65).
CREATE TABLE erasure_log (
  id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  run_id      uuid NOT NULL,
  table_name  text NOT NULL,
  record_id   uuid NOT NULL,
  cause       erasure_cause NOT NULL,
  erased_at   timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX erasure_log_time ON erasure_log (erased_at);

-- The log is written by the database on every delete of evidence or of an account (triggers in 0007), so it
-- cannot be incomplete: the restore replay depends on it. The retention process declares its run first:
--   SELECT set_config('mile.erasure_run', '<uuid>', true), set_config('mile.erasure_cause', 'expiry' | 'request', true);
-- A delete without a declared run is refused. Phase 7 adds the legal-hold check at this same point.
CREATE FUNCTION log_erasure() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  run   text := nullif(current_setting('mile.erasure_run', true), '');
  cause text := nullif(current_setting('mile.erasure_cause', true), '');
BEGIN
  IF run IS NULL OR cause IS NULL THEN
    RAISE EXCEPTION 'declare the erasure run before deleting from %', TG_TABLE_NAME USING ERRCODE = 'check_violation';
  END IF;
  INSERT INTO erasure_log (run_id, table_name, record_id, cause)
  VALUES (run::uuid, TG_TABLE_NAME, (to_jsonb(OLD) ->> TG_ARGV[0])::uuid, cause::erasure_cause);
  RETURN NULL;
END $$;

-------------------------------------------------------------------------------------------- background work
-- Payloads hold identifiers and codes only (DEC64). This check makes the rule structural: every value is a
-- number, a boolean, or a short lowercase token such as a UUID or a code. A name, an email address or a
-- sentence does not fit.
CREATE FUNCTION is_id_payload(p jsonb) RETURNS boolean LANGUAGE sql IMMUTABLE AS $$
  SELECT jsonb_typeof(p) = 'object' AND NOT EXISTS (
    SELECT 1 FROM jsonb_each(p) e
    WHERE e.key !~ '^[a-z][a-z0-9_]{0,63}$'
       OR NOT (
            jsonb_typeof(e.value) IN ('number', 'boolean', 'null')
         OR (jsonb_typeof(e.value) = 'string' AND (e.value #>> '{}') ~ '^[0-9a-z_.:-]{1,64}$')
         OR (jsonb_typeof(e.value) = 'array' AND NOT EXISTS (
               SELECT 1 FROM jsonb_array_elements(e.value) a
               WHERE NOT (jsonb_typeof(a) = 'number'
                          OR (jsonb_typeof(a) = 'string' AND (a #>> '{}') ~ '^[0-9a-z_.:-]{1,64}$'))))
       )
  )
$$;

-- Background jobs and scheduled work (DEC25, plan 6.2).
CREATE TABLE jobs (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  kind             text NOT NULL CHECK (kind ~ '^[a-z][a-z0-9_.]*$'),
  payload          jsonb NOT NULL DEFAULT '{}' CHECK (is_id_payload(payload)),
  dedupe_key       text UNIQUE CHECK (dedupe_key ~ '^[0-9a-z_.:-]{1,200}$'),
  state            job_state NOT NULL DEFAULT 'pending',
  run_at           timestamptz NOT NULL DEFAULT now(),
  attempts         integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  lease_until      timestamptz,
  last_error_code  text CHECK (last_error_code ~ '^[a-z0-9_.]{1,64}$'),
  created_at       timestamptz NOT NULL DEFAULT now(),
  finished_at      timestamptz
);
CREATE INDEX jobs_due ON jobs (run_at) WHERE state IN ('pending', 'running');

-- Messages to configured external channels (DEC70). In-app notifications get their own table in Phase 4.
-- available_at holds a message until the undo window has closed (plan 3.3).
CREATE TABLE outbox_messages (
  id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  channel            text NOT NULL CHECK (channel IN ('email', 'slack')),
  kind               text NOT NULL CHECK (kind ~ '^[a-z][a-z0-9_.]*$'),
  recipient_user_id  uuid REFERENCES users ON DELETE CASCADE,
  record_kind        text CHECK (record_kind ~ '^[a-z][a-z0-9_]*$'),
  record_id          uuid,
  state              job_state NOT NULL DEFAULT 'pending',
  available_at       timestamptz NOT NULL DEFAULT now(),
  attempts           integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  lease_until        timestamptz,
  last_error_code    text CHECK (last_error_code ~ '^[a-z0-9_.]{1,64}$'),
  created_at         timestamptz NOT NULL DEFAULT now(),
  delivered_at       timestamptz
);
CREATE INDEX outbox_messages_due ON outbox_messages (available_at) WHERE state IN ('pending', 'running');
CREATE INDEX outbox_messages_record ON outbox_messages (record_id);
CREATE INDEX outbox_messages_recipient ON outbox_messages (recipient_user_id);

-- Idempotency keys: one user, one task, 24 hours (plan 5.1). The request is kept as a hash (DEC64).
CREATE TABLE idempotency_keys (
  user_id        uuid NOT NULL REFERENCES users ON DELETE CASCADE,
  task_id        uuid NOT NULL REFERENCES tasks ON DELETE CASCADE,
  key            text NOT NULL CHECK (length(key) BETWEEN 8 AND 200),
  request_hash   bytea NOT NULL CHECK (length(request_hash) = 32),
  transition_id  uuid REFERENCES transitions ON DELETE CASCADE,
  created_at     timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, task_id, key)
);
CREATE INDEX idempotency_keys_created ON idempotency_keys (created_at);
CREATE INDEX idempotency_keys_task ON idempotency_keys (task_id);
CREATE INDEX idempotency_keys_transition ON idempotency_keys (transition_id);

--------------------------------------------------------------------------------------------- data inventory
-- The data inventory as a table: what each table holds about whom, its retention class and its place
-- in the erasure order (Data Handling and Integrity, Data inventory tab). Tests fail if a table is missing
-- or if a column pointing at a person is not classified.
CREATE TABLE data_inventory (
  table_name       text PRIMARY KEY,
  subject_column   text,                  -- the column naming whose data the row is (DEC61)
  author_columns   text[] NOT NULL DEFAULT '{}',   -- emptied when that person is erased (DEC61)
  retention_class  retention_class NOT NULL,
  erasure_step     integer,               -- order within one membership's erasure; NULL = not erased per person
  phase            integer NOT NULL,
  note             text
);

INSERT INTO data_inventory (table_name, subject_column, author_columns, retention_class, erasure_step, phase, note) VALUES
  ('installation',             NULL, '{}',                     'permanent',        NULL, 2, 'identifier, time zone, working week, key check'),
  ('organisations',            NULL, '{}',                     'permanent',        NULL, 2, NULL),
  ('departments',              NULL, '{}',                     'permanent',        NULL, 2, NULL),
  ('users',                    'id', '{}',                     'account',          8,    2, 'erased when no membership or role keeps the account'),
  ('cohorts',                  NULL, '{created_by}',           'permanent',        NULL, 2, NULL),
  ('cohort_checkpoints',       NULL, '{}',                     'permanent',        NULL, 2, NULL),
  ('memberships',              'user_id', '{}',                'review_record',    7,    2, 'deleted last, after the review record expires'),
  ('membership_mentor_events', 'membership_id', '{mentor_user_id,actor_user_id}', 'working_evidence', 7, 2, NULL),
  ('workflow_definitions',     NULL, '{}',                     'permanent',        NULL, 2, NULL),
  ('workflow_versions',        NULL, '{created_by}',           'permanent',        NULL, 2, 'immutable'),
  ('workflow_columns',         NULL, '{}',                     'permanent',        NULL, 2, 'immutable'),
  ('workflow_column_maps',     NULL, '{}',                     'permanent',        NULL, 2, 'immutable'),
  ('boards',                   NULL, '{}',                     'permanent',        NULL, 2, NULL),
  ('board_version_events',     NULL, '{actor_user_id}',        'permanent',        NULL, 2, NULL),
  ('reason_code_sets',         NULL, '{created_by}',           'permanent',        NULL, 2, 'immutable'),
  ('reason_codes',             NULL, '{}',                     'permanent',        NULL, 2, 'immutable'),
  ('skill_tags',               NULL, '{}',                     'permanent',        NULL, 2, NULL),
  ('tasks',                    'assignee_membership_id', '{created_by}', 'working_evidence', 6, 2, 'deleted when no membership still needs it'),
  ('task_tag_events',          'subject_membership_id', '{actor_user_id}', 'working_evidence', 6, 2, 'tag history; current tags are the view task_tags'),
  ('task_edits',               'subject_membership_id', '{actor_user_id}', 'working_evidence', 6, 2, 'field names only, no old text'),
  ('task_assignments',         'membership_id', '{actor_user_id}', 'working_evidence', 6, 2, NULL),
  ('transitions',              'subject_membership_id', '{actor_user_id}', 'working_evidence', 5, 2, NULL),
  ('reason_records',           'subject_membership_id', '{actor_user_id}', 'working_evidence', 4, 2, NULL),
  ('reason_confirmations',     NULL, '{actor_user_id}',        'working_evidence', 4,    2, 'with its reason record'),
  ('transition_undos',         NULL, '{}',                     'working_evidence', 4,    2, 'with its transitions'),
  ('block_events',             'subject_membership_id', '{actor_user_id}', 'working_evidence', 5, 2, NULL),
  ('block_approvals',          NULL, '{actor_user_id}',        'working_evidence', 5,    2, 'with its block event'),
  ('scope_changes',            'subject_membership_id', '{actor_user_id}', 'working_evidence', 5, 2, NULL),
  ('task_closures',            'subject_membership_id', '{actor_user_id}', 'working_evidence', 5, 2, NULL),
  ('settings',                 NULL, '{updated_by}',           'permanent',        NULL, 2, 'secrets encrypted (ADR-08)'),
  ('setting_limits',           NULL, '{}',                     'permanent',        NULL, 2, 'bounds for numeric settings'),
  ('settings_changes',         NULL, '{actor_user_id}',        'permanent',        NULL, 2, 'written by trigger; never holds a secret'),
  ('audit_actions',            NULL, '{}',                     'permanent',        NULL, 2, 'the audited events'),
  ('audit_events',             NULL, '{actor_user_id}',        'operational',      NULL, 2, '12 months (DEC57)'),
  ('erasure_log',              NULL, '{}',                     'permanent',        NULL, 2, 'identifiers only; copied to the backup folder (DEC60)'),
  ('jobs',                     NULL, '{}',                     'operational',      1,    2, 'cancelled when their record is erased'),
  ('outbox_messages',          'recipient_user_id', '{}',      'operational',      1,    2, '7 days after delivery, 30 after failure'),
  ('idempotency_keys',         'user_id', '{}',                'operational',      NULL, 2, '24 hours'),
  ('data_inventory',           NULL, '{}',                     'permanent',        NULL, 2, 'this table'),
  ('schema_migrations',        NULL, '{}',                     'permanent',        NULL, 2, 'written by mile migrate: versions, file names and checksums');
