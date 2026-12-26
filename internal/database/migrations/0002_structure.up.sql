-- 0002 Installation, organisation, departments, users, cohorts, memberships and mentors.

-- One row. The identifier binds an Enterprise licence (plan D16) and survives a restore or a move.
CREATE TABLE installation (
  singleton     boolean PRIMARY KEY DEFAULT true CHECK (singleton),
  id            uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
  time_zone     text NOT NULL DEFAULT 'UTC' CHECK (time_zone <> ''),  -- validated by the server's embedded tzdata
  working_days  smallint[] NOT NULL DEFAULT '{0,1,2,3,4}'               -- 0 = Sunday; default Sunday to Thursday
                CHECK (working_days <@ '{0,1,2,3,4,5,6}'::smallint[] AND cardinality(working_days) BETWEEN 1 AND 7),
  key_check     bytea,                                                  -- ADR-08 section 3
  created_at    timestamptz NOT NULL DEFAULT now()
);

-- One organisation per installation (plan D5).
CREATE TABLE organisations (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name        text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX organisations_one_row ON organisations ((true));

-- Community offers one department; the schema allows many (DEC29, plan 6.4).
CREATE TABLE departments (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  organisation_id  uuid NOT NULL REFERENCES organisations,
  name             text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
  created_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (organisation_id, name)
);

-- DEC59: name and work email only. Identity-provider links, role assignments and sessions arrive in Phase 3.
CREATE TABLE users (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  display_name    text NOT NULL CHECK (length(display_name) BETWEEN 1 AND 200),
  email           text NOT NULL UNIQUE CHECK (email = lower(email) AND email ~ '^[^@\s]+@[^@\s]+$' AND length(email) <= 320),
  password_hash   text,                                  -- Argon2id (plan D4); NULL for identity-provider-only accounts
  state           account_state NOT NULL DEFAULT 'active',
  created_at      timestamptz NOT NULL DEFAULT now(),
  deactivated_at  timestamptz,
  CHECK ((state = 'deactivated') = (deactivated_at IS NOT NULL))
);

-- A cohort is one intake of one department. The end date is required and at most five years after the
-- start (O64): retention runs from it, so an open-ended cohort would mean records that never expire (DEC62).
CREATE TABLE cohorts (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  department_id  uuid NOT NULL REFERENCES departments,
  name           text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
  starts_on      date NOT NULL,
  ends_on        date NOT NULL,
  created_by     uuid REFERENCES users,
  created_at     timestamptz NOT NULL DEFAULT now(),
  CHECK (ends_on >= starts_on),
  CONSTRAINT cohort_at_most_five_years CHECK (ends_on <= starts_on + 1830),
  UNIQUE (department_id, name)
);

-- Review checkpoints per cohort; the server seeds 30, 60 and 90 (DEC55).
CREATE TABLE cohort_checkpoints (
  cohort_id   uuid NOT NULL REFERENCES cohorts,
  day_offset  integer NOT NULL CHECK (day_offset BETWEEN 1 AND 1830),
  PRIMARY KEY (cohort_id, day_offset)
);

-- One intern in one cohort. The subject of all working evidence (DEC61).
-- Retention clock: coalesce(left_on, cohorts.ends_on), which is never later than the cohort's end.
CREATE TABLE memberships (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  cohort_id   uuid NOT NULL REFERENCES cohorts,
  user_id     uuid NOT NULL REFERENCES users,
  joined_on   date NOT NULL,
  left_on     date,
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (cohort_id, user_id),
  CHECK (left_on IS NULL OR left_on >= joined_on)
);
CREATE INDEX memberships_user ON memberships (user_id);

CREATE FUNCTION check_membership() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE cohort_end date;
BEGIN
  SELECT ends_on INTO cohort_end FROM cohorts WHERE id = NEW.cohort_id;
  IF NEW.joined_on > cohort_end OR NEW.left_on > cohort_end THEN
    RAISE EXCEPTION 'a membership cannot start or end after its cohort ends (%)', cohort_end USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER memberships_check BEFORE INSERT OR UPDATE ON memberships FOR EACH ROW EXECUTE FUNCTION check_membership();

CREATE FUNCTION check_cohort_dates() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF EXISTS (SELECT 1 FROM memberships WHERE cohort_id = NEW.id AND (joined_on > NEW.ends_on OR left_on > NEW.ends_on)) THEN
    RAISE EXCEPTION 'a cohort cannot end before one of its memberships' USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER cohorts_dates BEFORE UPDATE OF ends_on ON cohorts FOR EACH ROW EXECUTE FUNCTION check_cohort_dates();

-- Mentors of a membership, with history (DEC50). Append-only; the mentor link is emptied if the mentor is erased.
CREATE TABLE membership_mentor_events (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  seq             bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
  membership_id   uuid NOT NULL REFERENCES memberships,
  mentor_user_id  uuid REFERENCES users,
  action          mentor_action NOT NULL,
  actor_user_id   uuid REFERENCES users,
  occurred_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX membership_mentor_events_membership ON membership_mentor_events (membership_id, seq);
CREATE INDEX membership_mentor_events_mentor ON membership_mentor_events (mentor_user_id);
CREATE INDEX membership_mentor_events_actor ON membership_mentor_events (actor_user_id);

-- An intern is never their own mentor: a mentor confirms that intern's excusing reasons (DEC28).
CREATE FUNCTION check_mentor_event() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  m   memberships%ROWTYPE;
  cur mentor_action;
BEGIN
  IF NEW.mentor_user_id IS NULL OR NEW.actor_user_id IS NULL THEN
    RAISE EXCEPTION 'mentor and actor are required' USING ERRCODE = 'not_null_violation';
  END IF;
  SELECT * INTO m FROM memberships WHERE id = NEW.membership_id FOR NO KEY UPDATE;   -- one change at a time
  IF m.user_id = NEW.mentor_user_id THEN
    RAISE EXCEPTION 'an intern cannot be their own mentor' USING ERRCODE = 'check_violation';
  END IF;
  SELECT action INTO cur FROM membership_mentor_events
  WHERE membership_id = NEW.membership_id AND mentor_user_id = NEW.mentor_user_id ORDER BY seq DESC LIMIT 1;
  IF NEW.action = 'add' AND cur = 'add' THEN
    RAISE EXCEPTION 'already a mentor of this membership' USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.action = 'remove' AND cur IS DISTINCT FROM 'add' THEN
    RAISE EXCEPTION 'not a mentor of this membership' USING ERRCODE = 'check_violation';
  END IF;
  NEW.occurred_at := clock_timestamp();
  RETURN NEW;
END $$;
CREATE TRIGGER membership_mentor_events_check BEFORE INSERT ON membership_mentor_events
  FOR EACH ROW EXECUTE FUNCTION check_mentor_event();

CREATE VIEW membership_mentors_current AS
SELECT membership_id, mentor_user_id, occurred_at AS since
FROM (
  SELECT DISTINCT ON (membership_id, mentor_user_id) membership_id, mentor_user_id, action, occurred_at
  FROM membership_mentor_events
  WHERE mentor_user_id IS NOT NULL
  ORDER BY membership_id, mentor_user_id, seq DESC
) latest
WHERE action = 'add';

CREATE FUNCTION membership_user(p_membership uuid) RETURNS uuid LANGUAGE sql STABLE AS $$
  SELECT user_id FROM memberships WHERE id = p_membership
$$;
