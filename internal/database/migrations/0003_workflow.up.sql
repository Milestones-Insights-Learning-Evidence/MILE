-- 0003 Workflow definitions, immutable versions and columns, column maps, boards (ADR-07 sections 1 to 5).

CREATE TABLE workflow_definitions (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  department_id  uuid NOT NULL REFERENCES departments,
  name           text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
  created_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (department_id, name),
  UNIQUE (department_id, id)
);

-- A version and its columns are written in one transaction and never change afterwards.
CREATE TABLE workflow_versions (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  definition_id  uuid NOT NULL REFERENCES workflow_definitions,
  version        integer NOT NULL CHECK (version >= 1),
  created_by     uuid REFERENCES users,
  created_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (definition_id, version),
  UNIQUE (definition_id, id)
);
CREATE TRIGGER workflow_versions_stamp BEFORE INSERT ON workflow_versions
  FOR EACH ROW EXECUTE FUNCTION stamp_created();

CREATE TABLE workflow_columns (
  id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  version_id           uuid NOT NULL REFERENCES workflow_versions,
  column_key           uuid NOT NULL,                -- the same column across versions
  name                 text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
  position             integer NOT NULL CHECK (position >= 0),
  is_terminal          boolean NOT NULL DEFAULT false,
  dwell_limit_minutes  integer CHECK (dwell_limit_minutes > 0),   -- D11, O31
  UNIQUE (version_id, position),
  UNIQUE (version_id, column_key),
  UNIQUE (version_id, id)
);

-- Columns can be added only in the transaction that created their version (see stamp_created in 0001).
CREATE FUNCTION check_column_parent() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF (SELECT created_at FROM workflow_versions WHERE id = NEW.version_id) IS DISTINCT FROM transaction_timestamp() THEN
    RAISE EXCEPTION 'a published workflow version cannot gain columns; create a new version' USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER workflow_columns_parent BEFORE INSERT ON workflow_columns
  FOR EACH ROW EXECUTE FUNCTION check_column_parent();

-- A version needs at least one terminal and one non-terminal column (ADR-07 section 2). Checked at commit.
CREATE FUNCTION check_workflow_version() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM workflow_columns WHERE version_id = NEW.id AND is_terminal)
     OR NOT EXISTS (SELECT 1 FROM workflow_columns WHERE version_id = NEW.id AND NOT is_terminal) THEN
    RAISE EXCEPTION 'workflow version % needs at least one terminal and one non-terminal column', NEW.id
      USING ERRCODE = 'check_violation';
  END IF;
  RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER workflow_versions_valid AFTER INSERT ON workflow_versions
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_workflow_version();

-- Where each column of an old version goes when a board moves to a newer one (DEC78).
CREATE TABLE workflow_column_maps (
  from_version_id  uuid NOT NULL,
  from_column_id   uuid NOT NULL,
  to_version_id    uuid NOT NULL,
  to_column_id     uuid NOT NULL,
  PRIMARY KEY (from_version_id, to_version_id, from_column_id),
  FOREIGN KEY (from_version_id, from_column_id) REFERENCES workflow_columns (version_id, id),
  FOREIGN KEY (to_version_id, to_column_id) REFERENCES workflow_columns (version_id, id),
  CHECK (from_version_id <> to_version_id)
);

CREATE FUNCTION check_column_map() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  f workflow_versions%ROWTYPE;
  t workflow_versions%ROWTYPE;
BEGIN
  SELECT * INTO f FROM workflow_versions WHERE id = NEW.from_version_id;
  SELECT * INTO t FROM workflow_versions WHERE id = NEW.to_version_id;
  IF f.definition_id <> t.definition_id OR t.version <= f.version THEN
    RAISE EXCEPTION 'a column map goes to a newer version of the same workflow definition' USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER workflow_column_maps_check BEFORE INSERT ON workflow_column_maps
  FOR EACH ROW EXECUTE FUNCTION check_column_map();

-- One board per cohort (DEC48), following one version of a definition from the cohort's department.
CREATE TABLE boards (
  id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  cohort_id            uuid NOT NULL UNIQUE REFERENCES cohorts,
  definition_id        uuid NOT NULL,
  workflow_version_id  uuid NOT NULL,
  created_at           timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (definition_id, workflow_version_id) REFERENCES workflow_versions (definition_id, id)
);

CREATE FUNCTION check_board() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'UPDATE' THEN
    IF NEW.cohort_id <> OLD.cohort_id OR NEW.definition_id <> OLD.definition_id THEN
      RAISE EXCEPTION 'a board cannot change cohort or workflow definition' USING ERRCODE = 'check_violation';
    END IF;
    IF NEW.workflow_version_id <> OLD.workflow_version_id
       AND (SELECT version FROM workflow_versions WHERE id = NEW.workflow_version_id)
           <= (SELECT version FROM workflow_versions WHERE id = OLD.workflow_version_id) THEN
      RAISE EXCEPTION 'a board only moves to a newer workflow version' USING ERRCODE = 'check_violation';
    END IF;
  END IF;
  IF (SELECT department_id FROM cohorts WHERE id = NEW.cohort_id)
     IS DISTINCT FROM (SELECT department_id FROM workflow_definitions WHERE id = NEW.definition_id) THEN
    RAISE EXCEPTION 'board, cohort and workflow definition must belong to one department' USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER boards_check BEFORE INSERT OR UPDATE ON boards FOR EACH ROW EXECUTE FUNCTION check_board();

-- History of the board's workflow version. Append-only.
CREATE TABLE board_version_events (
  id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  seq                  bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
  board_id             uuid NOT NULL REFERENCES boards,
  workflow_version_id  uuid NOT NULL REFERENCES workflow_versions,
  actor_user_id        uuid REFERENCES users,
  occurred_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX board_version_events_board ON board_version_events (board_id, seq);
CREATE INDEX board_version_events_actor ON board_version_events (actor_user_id);

CREATE FUNCTION fill_board_version_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.actor_user_id IS NULL THEN
    RAISE EXCEPTION 'actor is required' USING ERRCODE = 'not_null_violation';
  END IF;
  NEW.occurred_at := clock_timestamp();
  RETURN NEW;
END $$;
CREATE TRIGGER board_version_events_fill BEFORE INSERT ON board_version_events
  FOR EACH ROW EXECUTE FUNCTION fill_board_version_event();

-- At commit: the board's version is its latest recorded version event, and no open card is left on
-- another version (DEC78: the switch and the remap of every open card are one transaction).
CREATE FUNCTION check_board_consistent() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  bid uuid;
  b   boards%ROWTYPE;
BEGIN
  IF TG_TABLE_NAME = 'boards' THEN bid := NEW.id; ELSE bid := NEW.board_id; END IF;
  SELECT * INTO b FROM boards WHERE id = bid;
  IF NOT FOUND THEN RETURN NULL; END IF;
  IF (SELECT workflow_version_id FROM board_version_events WHERE board_id = bid ORDER BY seq DESC LIMIT 1)
     IS DISTINCT FROM b.workflow_version_id THEN
    RAISE EXCEPTION 'board % and its latest board_version_events row disagree', bid USING ERRCODE = 'check_violation';
  END IF;
  IF EXISTS (SELECT 1 FROM tasks WHERE board_id = bid AND closed_at IS NULL
             AND workflow_version_id <> b.workflow_version_id) THEN
    RAISE EXCEPTION 'board % has an open card that was not remapped to the new workflow version', bid
      USING ERRCODE = 'check_violation';
  END IF;
  RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER boards_consistent AFTER INSERT OR UPDATE OF workflow_version_id ON boards
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_board_consistent();
CREATE CONSTRAINT TRIGGER board_version_events_consistent AFTER INSERT ON board_version_events
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_board_consistent();
