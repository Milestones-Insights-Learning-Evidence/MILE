-- 0004 Reason code sets and codes, with the seeded defaults (DEC12, DEC13, DEC41, DEC51, DEC52; plan 3.3).
-- Editing wording, adding or retiring a code, or changing a flag inserts a new set version.
-- A set and its codes are written in one transaction and never change afterwards.

CREATE TABLE reason_code_sets (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  version     integer NOT NULL UNIQUE CHECK (version >= 1),
  created_by  uuid REFERENCES users,
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER reason_code_sets_stamp BEFORE INSERT ON reason_code_sets
  FOR EACH ROW EXECUTE FUNCTION stamp_created();

-- One code with an optional intern label and an optional mentor label (DEC52).
-- A code without an intern label is mentor-only. code_key stays the same across set versions.
CREATE TABLE reason_codes (
  id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  set_id              uuid NOT NULL REFERENCES reason_code_sets,
  code_key            uuid NOT NULL,
  intern_label        text CHECK (length(intern_label) BETWEEN 1 AND 200),
  mentor_label        text CHECK (length(mentor_label) BETWEEN 1 AND 200),
  flag                reason_flag NOT NULL,
  needs_confirmation  boolean NOT NULL DEFAULT false,   -- applies when an intern chooses it (DEC28)
  position            integer NOT NULL CHECK (position >= 0),
  CHECK (intern_label IS NOT NULL OR mentor_label IS NOT NULL),
  UNIQUE (set_id, code_key),
  UNIQUE (set_id, position),
  UNIQUE (set_id, id)
);

-- Codes can be added only in the transaction that created their set (see stamp_created in 0001).
CREATE FUNCTION check_code_parent() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF (SELECT created_at FROM reason_code_sets WHERE id = NEW.set_id) IS DISTINCT FROM transaction_timestamp() THEN
    RAISE EXCEPTION 'a published reason code set cannot gain codes; create a new version' USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER reason_codes_parent BEFORE INSERT ON reason_codes
  FOR EACH ROW EXECUTE FUNCTION check_code_parent();

-- A set must offer both lists, or backward moves could not be completed. Checked at commit.
CREATE FUNCTION check_reason_code_set() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM reason_codes WHERE set_id = NEW.id AND intern_label IS NOT NULL)
     OR NOT EXISTS (SELECT 1 FROM reason_codes WHERE set_id = NEW.id AND mentor_label IS NOT NULL) THEN
    RAISE EXCEPTION 'reason code set % needs at least one intern reason and one mentor reason', NEW.version
      USING ERRCODE = 'check_violation';
  END IF;
  RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER reason_code_sets_valid AFTER INSERT ON reason_code_sets
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_reason_code_set();

-- The current set is the highest version.
CREATE VIEW reason_code_set_current AS
SELECT id, version FROM reason_code_sets ORDER BY version DESC LIMIT 1;

-- Seeded defaults, version 1. Companies edit them by creating new versions.
WITH s AS (
  INSERT INTO reason_code_sets (version) VALUES (1) RETURNING id
)
INSERT INTO reason_codes (set_id, code_key, intern_label, mentor_label, flag, needs_confirmation, position)
SELECT s.id, gen_random_uuid(), v.intern_label, v.mentor_label, v.flag::reason_flag, v.needs_confirmation, v.position
FROM s, (VALUES
  ('I need to research this more', 'Needs more practice on this skill', 'counts',         false, 0),
  ('I misunderstood the task',     'Misread the requirements',          'counts',         false, 1),
  ('I missed a detail',            'Missed details',                    'counts',         false, 2),
  ('The requirements changed',     'Requirements changed',              'does_not_count', true,  3),
  ('I''m waiting on someone else', 'Blocked by a third party',          'does_not_count', true,  4),
  ('By mistake',                   'By mistake',                        'does_not_count', true,  5),
  (NULL,                           'My brief was unclear',              'does_not_count', false, 6)
) AS v (intern_label, mentor_label, flag, needs_confirmation, position);
