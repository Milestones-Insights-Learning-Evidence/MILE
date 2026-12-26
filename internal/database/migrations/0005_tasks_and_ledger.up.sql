-- 0005 Skill tags, tasks and the movement history (ADR-07; plan sections 3 and 5; DEC50, DEC53, DEC61, DEC69).
--
-- How a change to a task is written, always in one transaction:
--   1. UPDATE tasks ... SET version = <expected version + 1> WHERE id = ... AND version = <expected version>
--      (no row updated = stale request = 409);
--   2. INSERT the event row(s) that describe the change.
-- The event triggers lock the task row, take the time, the subject and the task version from the database,
-- and refuse an event that disagrees with the task. A deferred check refuses to commit a task change that
-- has no event. Event tables are append-only (0007).

------------------------------------------------------------------------------------------------- skill tags
CREATE TABLE skill_tags (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  department_id  uuid NOT NULL REFERENCES departments,
  name           text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
  created_at     timestamptz NOT NULL DEFAULT now(),
  retired_at     timestamptz,
  UNIQUE (department_id, name)
);

-- Every department starts with the tag "General", pre-selected on new tasks (D7, DEC40).
CREATE FUNCTION seed_general_tag() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  INSERT INTO skill_tags (department_id, name) VALUES (NEW.id, 'General');
  RETURN NULL;
END $$;
CREATE TRIGGER departments_seed_general_tag AFTER INSERT ON departments
  FOR EACH ROW EXECUTE FUNCTION seed_general_tag();

------------------------------------------------------------------------------------------------------ tasks
CREATE TABLE tasks (
  id                      uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  board_id                uuid NOT NULL REFERENCES boards,
  workflow_version_id     uuid NOT NULL,
  column_id               uuid NOT NULL,
  assignee_membership_id  uuid NOT NULL REFERENCES memberships,          -- one intern assignee (DEC50)
  title                   text NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
  description             text NOT NULL DEFAULT '' CHECK (length(description) <= 20000),
  external_ref            text CHECK (length(external_ref) BETWEEN 1 AND 200),   -- DEC9; CSV re-import key
  time_allowance_minutes  integer CHECK (time_allowance_minutes > 0),            -- O31
  rank                    text COLLATE "C" NOT NULL CHECK (rank ~ '^[0-9a-z]{1,64}$'),  -- order inside a column (DEC80)
  is_blocked              boolean NOT NULL DEFAULT false,                         -- DEC49
  version                 bigint NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_by              uuid REFERENCES users,
  created_at              timestamptz NOT NULL DEFAULT now(),
  closed_at               timestamptz,                                            -- abandoned (DEC81)
  FOREIGN KEY (workflow_version_id, column_id) REFERENCES workflow_columns (version_id, id),
  UNIQUE (board_id, external_ref)
);
CREATE INDEX tasks_board_column ON tasks (board_id, column_id, rank);
CREATE INDEX tasks_assignee ON tasks (assignee_membership_id);
CREATE INDEX tasks_created_by ON tasks (created_by);

-- Consistency and the version rule (ADR-07 sections 6, 9, 12).
CREATE FUNCTION check_task() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  b boards%ROWTYPE;
  n tasks%ROWTYPE;
BEGIN
  IF TG_OP = 'UPDATE' AND is_retention() THEN RETURN NEW; END IF;   -- emptying author links (DEC61)

  -- A shared lock on the board row: a version switch waits for task writes in flight, and task writes
  -- wait for a switch, so no card can be written against a version the board is leaving.
  SELECT * INTO b FROM boards WHERE id = NEW.board_id FOR SHARE;
  IF NEW.workflow_version_id <> b.workflow_version_id THEN
    RAISE EXCEPTION 'task must use its board''s current workflow version' USING ERRCODE = 'check_violation';
  END IF;
  IF (SELECT cohort_id FROM memberships WHERE id = NEW.assignee_membership_id) <> b.cohort_id THEN
    RAISE EXCEPTION 'assignee must be a membership in the board''s cohort' USING ERRCODE = 'check_violation';
  END IF;

  IF TG_OP = 'INSERT' THEN
    IF NEW.version <> 1 OR NEW.closed_at IS NOT NULL OR NEW.is_blocked THEN
      RAISE EXCEPTION 'a new task starts at version 1, open and unblocked' USING ERRCODE = 'check_violation';
    END IF;
    IF (SELECT is_terminal FROM workflow_columns WHERE id = NEW.column_id) THEN
      RAISE EXCEPTION 'a task is created in a non-terminal column' USING ERRCODE = 'check_violation';
    END IF;
    NEW.created_at := clock_timestamp();
    RETURN NEW;
  END IF;

  IF OLD.closed_at IS NOT NULL THEN
    RAISE EXCEPTION 'task % is closed and cannot change', OLD.id USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.board_id <> OLD.board_id OR NEW.created_at <> OLD.created_at
     OR NEW.created_by IS DISTINCT FROM OLD.created_by THEN
    RAISE EXCEPTION 'board and creation fields of a task cannot change' USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.closed_at IS NOT NULL THEN
    NEW.closed_at := clock_timestamp();   -- the closing time is the database's, not the client's
  END IF;

  -- Only a change of rank may keep the version (DEC80). Anything else raises it by exactly one.
  n := NEW; n.rank := OLD.rank; n.version := OLD.version;
  IF (NEW.version = OLD.version AND n IS DISTINCT FROM OLD)
     OR NEW.version NOT IN (OLD.version, OLD.version + 1) THEN
    RAISE EXCEPTION 'every task change must raise its version by exactly 1 (stale request?)'
      USING ERRCODE = 'serialization_failure';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER tasks_check BEFORE INSERT OR UPDATE ON tasks FOR EACH ROW EXECUTE FUNCTION check_task();

-------------------------------------------------------------------------------------------------- task tags
-- Tags decide which skill a counted reason is attributed to, so their history is kept (plan 5.2).
-- The current tags of a task are the view task_tags.
CREATE TABLE task_tag_events (
  id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  seq                    bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
  task_id                uuid NOT NULL REFERENCES tasks,
  tag_id                 uuid NOT NULL REFERENCES skill_tags,
  action                 tag_action NOT NULL,
  subject_membership_id  uuid NOT NULL REFERENCES memberships,   -- set by trigger
  actor_user_id          uuid REFERENCES users,
  task_version           bigint NOT NULL,                        -- set by trigger
  occurred_at            timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX task_tag_events_task ON task_tag_events (task_id, tag_id, seq);
CREATE INDEX task_tag_events_tag ON task_tag_events (tag_id);
CREATE INDEX task_tag_events_subject ON task_tag_events (subject_membership_id);
CREATE INDEX task_tag_events_actor ON task_tag_events (actor_user_id);

CREATE VIEW task_tags AS
SELECT task_id, tag_id
FROM (
  SELECT DISTINCT ON (task_id, tag_id) task_id, tag_id, action
  FROM task_tag_events ORDER BY task_id, tag_id, seq DESC
) latest
WHERE action = 'add';

CREATE FUNCTION fill_task_tag_event() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  t   tasks%ROWTYPE;
  g   skill_tags%ROWTYPE;
  cur tag_action;
BEGIN
  IF NEW.actor_user_id IS NULL THEN
    RAISE EXCEPTION 'actor is required' USING ERRCODE = 'not_null_violation';
  END IF;
  SELECT * INTO t FROM tasks WHERE id = NEW.task_id FOR NO KEY UPDATE;
  IF t.closed_at IS NOT NULL THEN
    RAISE EXCEPTION 'task % is closed', t.id USING ERRCODE = 'check_violation';
  END IF;
  SELECT * INTO g FROM skill_tags WHERE id = NEW.tag_id;
  IF g.department_id <> (SELECT c.department_id FROM boards b JOIN cohorts c ON c.id = b.cohort_id WHERE b.id = t.board_id) THEN
    RAISE EXCEPTION 'tag and task must belong to one department' USING ERRCODE = 'check_violation';
  END IF;
  SELECT action INTO cur FROM task_tag_events
  WHERE task_id = NEW.task_id AND tag_id = NEW.tag_id ORDER BY seq DESC LIMIT 1;
  IF NEW.action = 'add' THEN
    IF g.retired_at IS NOT NULL THEN
      RAISE EXCEPTION 'tag % is retired', g.name USING ERRCODE = 'check_violation';
    END IF;
    IF cur = 'add' THEN
      RAISE EXCEPTION 'the task already has this tag' USING ERRCODE = 'check_violation';
    END IF;
  ELSIF cur IS DISTINCT FROM 'add' THEN
    RAISE EXCEPTION 'the task does not have this tag' USING ERRCODE = 'check_violation';
  END IF;
  NEW.subject_membership_id := t.assignee_membership_id;
  NEW.task_version := t.version;
  NEW.occurred_at := clock_timestamp();
  RETURN NEW;
END $$;
CREATE TRIGGER task_tag_events_fill BEFORE INSERT ON task_tag_events
  FOR EACH ROW EXECUTE FUNCTION fill_task_tag_event();

-- Each task keeps at least one tag (D7). Checked at commit.
CREATE FUNCTION check_task_keeps_tag() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.action = 'remove' AND EXISTS (SELECT 1 FROM tasks WHERE id = NEW.task_id)
     AND NOT EXISTS (SELECT 1 FROM task_tags WHERE task_id = NEW.task_id) THEN
    RAISE EXCEPTION 'task % needs at least one skill tag', NEW.task_id USING ERRCODE = 'check_violation';
  END IF;
  RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER task_tag_events_keep_one AFTER INSERT ON task_tag_events
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_task_keeps_tag();

------------------------------------------------------------------------------- text edits, assignments
-- Who changed a task's text and when. Field names only: the old text is not kept (DEC66).
CREATE TABLE task_edits (
  id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  seq                    bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
  task_id                uuid NOT NULL REFERENCES tasks,
  changed                text[] NOT NULL
                         CHECK (cardinality(changed) >= 1
                                AND changed <@ ARRAY['title', 'description', 'external_ref', 'time_allowance']),
  subject_membership_id  uuid NOT NULL REFERENCES memberships,   -- set by trigger
  actor_user_id          uuid REFERENCES users,
  task_version           bigint NOT NULL,                        -- set by trigger
  occurred_at            timestamptz NOT NULL DEFAULT now(),
  UNIQUE (task_id, task_version)
);
CREATE INDEX task_edits_subject ON task_edits (subject_membership_id);
CREATE INDEX task_edits_actor ON task_edits (actor_user_id);

CREATE TABLE task_assignments (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  seq            bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
  task_id        uuid NOT NULL REFERENCES tasks,
  membership_id  uuid NOT NULL REFERENCES memberships,
  actor_user_id  uuid REFERENCES users,
  task_version   bigint NOT NULL,                                -- set by trigger
  occurred_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (task_id, task_version)
);
CREATE INDEX task_assignments_task ON task_assignments (task_id, seq);
CREATE INDEX task_assignments_membership ON task_assignments (membership_id);
CREATE INDEX task_assignments_actor ON task_assignments (actor_user_id);

CREATE FUNCTION fill_task_assignment() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  t    tasks%ROWTYPE;
  prev uuid;
BEGIN
  IF NEW.actor_user_id IS NULL THEN
    RAISE EXCEPTION 'actor is required' USING ERRCODE = 'not_null_violation';
  END IF;
  SELECT * INTO t FROM tasks WHERE id = NEW.task_id FOR NO KEY UPDATE;
  IF t.closed_at IS NOT NULL THEN
    RAISE EXCEPTION 'task % is closed', t.id USING ERRCODE = 'check_violation';
  END IF;
  IF t.assignee_membership_id <> NEW.membership_id THEN
    RAISE EXCEPTION 'set the task''s assignee before recording the assignment' USING ERRCODE = 'check_violation';
  END IF;
  SELECT membership_id INTO prev FROM task_assignments WHERE task_id = NEW.task_id ORDER BY seq DESC LIMIT 1;
  IF prev = NEW.membership_id THEN
    RAISE EXCEPTION 'the task is already assigned to this intern' USING ERRCODE = 'check_violation';
  END IF;
  NEW.task_version := t.version;
  NEW.occurred_at := clock_timestamp();
  RETURN NEW;
END $$;
CREATE TRIGGER task_assignments_fill BEFORE INSERT ON task_assignments
  FOR EACH ROW EXECUTE FUNCTION fill_task_assignment();

------------------------------------------------------------------------------------------------ transitions
CREATE TABLE transitions (
  id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  seq                    bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
  task_id                uuid NOT NULL REFERENCES tasks,
  kind                   transition_kind NOT NULL,
  workflow_version_id    uuid NOT NULL,
  from_column_id         uuid REFERENCES workflow_columns,   -- set by trigger; previous version's column for a remap
  to_column_id           uuid NOT NULL,
  subject_membership_id  uuid NOT NULL REFERENCES memberships,  -- set by trigger: the assignee at that moment
  actor_user_id          uuid REFERENCES users,                  -- emptied if the actor is erased (DEC61)
  is_backward            boolean NOT NULL DEFAULT false,         -- set by trigger (ADR-07 section 4)
  time_in_prev_state_ms  bigint CHECK (time_in_prev_state_ms >= 0),  -- set by trigger (plan D8)
  task_version           bigint NOT NULL,                        -- set by trigger: the task version after this event
  occurred_at            timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (workflow_version_id, to_column_id) REFERENCES workflow_columns (version_id, id),
  CHECK ((kind = 'enter') = (from_column_id IS NULL)),
  CHECK (kind = 'move' OR NOT is_backward),
  UNIQUE (task_id, task_version)
);
CREATE INDEX transitions_task ON transitions (task_id, seq);
CREATE INDEX transitions_subject ON transitions (subject_membership_id);
CREATE INDEX transitions_actor ON transitions (actor_user_id);

CREATE FUNCTION fill_transition() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  t     tasks%ROWTYPE;
  prev  transitions%ROWTYPE;
  fpos  integer;
  fterm boolean;
  tpos  integer;
BEGIN
  IF NEW.actor_user_id IS NULL THEN
    RAISE EXCEPTION 'actor is required' USING ERRCODE = 'not_null_violation';
  END IF;
  SELECT * INTO t FROM tasks WHERE id = NEW.task_id FOR NO KEY UPDATE;
  -- A closed task keeps its last column, in the version it was closed under; it is never remapped.
  IF t.closed_at IS NOT NULL THEN
    RAISE EXCEPTION 'task % is closed', t.id USING ERRCODE = 'check_violation';
  END IF;
  -- The task pointer is updated first, in the same transaction; the ledger row must agree with it.
  IF t.column_id <> NEW.to_column_id OR t.workflow_version_id <> NEW.workflow_version_id THEN
    RAISE EXCEPTION 'update the task to the target column before recording the transition'
      USING ERRCODE = 'check_violation';
  END IF;

  NEW.occurred_at := clock_timestamp();
  NEW.subject_membership_id := t.assignee_membership_id;
  NEW.task_version := t.version;
  NEW.is_backward := false;

  SELECT * INTO prev FROM transitions WHERE task_id = NEW.task_id ORDER BY seq DESC LIMIT 1;
  IF NOT FOUND THEN
    IF NEW.kind <> 'enter' THEN
      RAISE EXCEPTION 'the first transition of a task is its enter event' USING ERRCODE = 'check_violation';
    END IF;
    NEW.from_column_id := NULL;
    NEW.time_in_prev_state_ms := NULL;
    RETURN NEW;
  END IF;

  IF NEW.kind = 'enter' THEN
    RAISE EXCEPTION 'task % already has its enter event', t.id USING ERRCODE = 'check_violation';
  END IF;
  IF t.version <= prev.task_version THEN
    RAISE EXCEPTION 'raise the task version before recording a transition' USING ERRCODE = 'serialization_failure';
  END IF;
  -- Time never runs backwards within one task, even if the server clock is stepped back.
  NEW.occurred_at := greatest(NEW.occurred_at, prev.occurred_at);
  NEW.from_column_id := prev.to_column_id;
  NEW.time_in_prev_state_ms := (extract(epoch FROM (NEW.occurred_at - prev.occurred_at)) * 1000)::bigint;

  IF NEW.kind = 'remap' THEN
    IF prev.workflow_version_id = NEW.workflow_version_id OR NOT EXISTS (
         SELECT 1 FROM workflow_column_maps
         WHERE from_version_id = prev.workflow_version_id AND from_column_id = prev.to_column_id
           AND to_version_id = NEW.workflow_version_id AND to_column_id = NEW.to_column_id) THEN
      RAISE EXCEPTION 'a remap must follow the column map to a new version (DEC78)' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
  END IF;

  -- move and undo stay inside one version and change column
  IF prev.workflow_version_id <> NEW.workflow_version_id THEN
    RAISE EXCEPTION 'the board changed version; remap the task first' USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.from_column_id = NEW.to_column_id THEN
    RAISE EXCEPTION 'a drop into the same column is not a transition (ADR-07 section 6)' USING ERRCODE = 'check_violation';
  END IF;

  IF NEW.kind = 'move' THEN
    SELECT position, is_terminal INTO fpos, fterm FROM workflow_columns WHERE id = NEW.from_column_id;
    SELECT position INTO tpos FROM workflow_columns WHERE id = NEW.to_column_id;
    NEW.is_backward := (tpos < fpos) OR fterm;   -- DEC49
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER transitions_fill BEFORE INSERT ON transitions FOR EACH ROW EXECUTE FUNCTION fill_transition();

---------------------------------------------------------------------------------------------------- reasons
CREATE TABLE reason_records (
  id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  transition_id          uuid NOT NULL UNIQUE REFERENCES transitions,
  code_set_id            uuid NOT NULL,
  code_id                uuid NOT NULL,
  list_used              reason_list NOT NULL DEFAULT 'intern',   -- set by trigger from who made the move
  needs_confirmation     boolean NOT NULL DEFAULT false,          -- set by trigger
  subject_membership_id  uuid NOT NULL REFERENCES memberships,   -- set by trigger
  actor_user_id          uuid REFERENCES users,                   -- set by trigger: the mover (DEC10)
  occurred_at            timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (code_set_id, code_id) REFERENCES reason_codes (set_id, id)
);
CREATE INDEX reason_records_subject ON reason_records (subject_membership_id);
CREATE INDEX reason_records_actor ON reason_records (actor_user_id);

-- The list is not the client's choice: the task's own intern gets the intern list, anyone else is a
-- mentor or administrator and gets the mentor list (DEC10, DEC11, DEC50).
CREATE FUNCTION fill_reason_record() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  tr transitions%ROWTYPE;
  c  reason_codes%ROWTYPE;
BEGIN
  SELECT * INTO tr FROM transitions WHERE id = NEW.transition_id;
  IF tr.kind <> 'move' OR NOT tr.is_backward THEN
    RAISE EXCEPTION 'a reason belongs to a backward move' USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.code_set_id <> (SELECT id FROM reason_code_set_current) THEN
    RAISE EXCEPTION 'the reason must come from the current code set' USING ERRCODE = 'check_violation';
  END IF;
  NEW.list_used := CASE WHEN tr.actor_user_id = membership_user(tr.subject_membership_id)
                        THEN 'intern' ELSE 'mentor' END;
  SELECT * INTO c FROM reason_codes WHERE id = NEW.code_id;
  IF (NEW.list_used = 'intern' AND c.intern_label IS NULL) OR (NEW.list_used = 'mentor' AND c.mentor_label IS NULL) THEN
    RAISE EXCEPTION 'code is not on the % list', NEW.list_used USING ERRCODE = 'check_violation';
  END IF;
  NEW.needs_confirmation := (NEW.list_used = 'intern' AND c.needs_confirmation);
  NEW.subject_membership_id := tr.subject_membership_id;
  NEW.actor_user_id := tr.actor_user_id;
  NEW.occurred_at := clock_timestamp();
  RETURN NEW;
END $$;
CREATE TRIGGER reason_records_fill BEFORE INSERT ON reason_records FOR EACH ROW EXECUTE FUNCTION fill_reason_record();

-- Settling an intern's excusing reason (DEC28, DEC53). One settlement per reason.
CREATE TABLE reason_confirmations (
  id                       uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  reason_record_id         uuid NOT NULL UNIQUE REFERENCES reason_records,
  outcome                  confirmation_outcome NOT NULL,
  replacement_code_set_id  uuid,
  replacement_code_id      uuid,
  actor_user_id            uuid REFERENCES users,
  occurred_at              timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (replacement_code_set_id, replacement_code_id) REFERENCES reason_codes (set_id, id),
  CHECK ((outcome = 'rejected') = (replacement_code_id IS NOT NULL)),
  CHECK ((replacement_code_id IS NULL) = (replacement_code_set_id IS NULL))
);
CREATE INDEX reason_confirmations_actor ON reason_confirmations (actor_user_id);

------------------------------------------------------------------------------------------------------- undo
CREATE TABLE transition_undos (
  undone_transition_id  uuid PRIMARY KEY REFERENCES transitions,
  undo_transition_id    uuid NOT NULL UNIQUE REFERENCES transitions
);

CREATE FUNCTION check_reason_confirmation() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  r reason_records%ROWTYPE;
BEGIN
  IF NEW.actor_user_id IS NULL THEN
    RAISE EXCEPTION 'actor is required' USING ERRCODE = 'not_null_violation';
  END IF;
  SELECT * INTO r FROM reason_records WHERE id = NEW.reason_record_id;
  PERFORM 1 FROM tasks WHERE id = (SELECT task_id FROM transitions WHERE id = r.transition_id) FOR NO KEY UPDATE;
  IF NOT r.needs_confirmation THEN
    RAISE EXCEPTION 'this reason is final when chosen and takes no confirmation' USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.actor_user_id = membership_user(r.subject_membership_id) THEN
    RAISE EXCEPTION 'an intern cannot settle their own reason' USING ERRCODE = 'insufficient_privilege';
  END IF;
  IF EXISTS (SELECT 1 FROM transition_undos WHERE undone_transition_id = r.transition_id) THEN
    RAISE EXCEPTION 'the move was undone; its confirmation is cancelled' USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.outcome = 'rejected' THEN
    IF NEW.replacement_code_set_id <> (SELECT id FROM reason_code_set_current)
       OR (SELECT mentor_label FROM reason_codes WHERE id = NEW.replacement_code_id) IS NULL THEN
      RAISE EXCEPTION 'a rejection needs a reason from the current mentor list' USING ERRCODE = 'check_violation';
    END IF;
  END IF;
  NEW.occurred_at := clock_timestamp();
  RETURN NEW;
END $$;
CREATE TRIGGER reason_confirmations_check BEFORE INSERT ON reason_confirmations
  FOR EACH ROW EXECUTE FUNCTION check_reason_confirmation();

-- Only the mover, inside the window, with the task unchanged since the move (ADR-07 section 11).
CREATE FUNCTION check_undo() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  m transitions%ROWTYPE;
  u transitions%ROWTYPE;
  window_s integer;
BEGIN
  SELECT * INTO m FROM transitions WHERE id = NEW.undone_transition_id;
  SELECT * INTO u FROM transitions WHERE id = NEW.undo_transition_id;
  SELECT (value #>> '{}')::integer INTO window_s FROM settings WHERE key = 'undo.window_seconds';
  window_s := coalesce(window_s, 60);
  IF m.kind <> 'move' OR u.kind <> 'undo' OR m.task_id <> u.task_id THEN
    RAISE EXCEPTION 'an undo links an undo transition to a move of the same task' USING ERRCODE = 'check_violation';
  END IF;
  IF u.actor_user_id IS DISTINCT FROM m.actor_user_id THEN
    RAISE EXCEPTION 'only the person who made the move can undo it' USING ERRCODE = 'insufficient_privilege';
  END IF;
  IF u.to_column_id <> m.from_column_id OR u.task_version <> m.task_version + 1 THEN
    RAISE EXCEPTION 'the task changed since the move' USING ERRCODE = 'serialization_failure';
  END IF;
  IF u.occurred_at - m.occurred_at > make_interval(secs => window_s) THEN
    RAISE EXCEPTION 'the undo window of % seconds has passed', window_s USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER transition_undos_check BEFORE INSERT ON transition_undos FOR EACH ROW EXECUTE FUNCTION check_undo();

-- At commit: a backward move has its reason, and an undo transition has its link.
CREATE FUNCTION check_transition_complete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.is_backward AND NOT EXISTS (SELECT 1 FROM reason_records WHERE transition_id = NEW.id) THEN
    RAISE EXCEPTION 'a backward move needs a reason (428)' USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.kind = 'undo' AND NOT EXISTS (SELECT 1 FROM transition_undos WHERE undo_transition_id = NEW.id) THEN
    RAISE EXCEPTION 'an undo transition needs its link to the undone move' USING ERRCODE = 'check_violation';
  END IF;
  RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER transitions_complete AFTER INSERT ON transitions
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_transition_complete();

----------------------------------------------------------------------------------------------------- blocks
CREATE TABLE block_events (
  id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  seq                    bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
  task_id                uuid NOT NULL REFERENCES tasks,
  action                 block_action NOT NULL,
  note                   text CHECK (length(btrim(note)) BETWEEN 1 AND 2000),   -- DEC69
  subject_membership_id  uuid NOT NULL REFERENCES memberships,   -- set by trigger
  actor_user_id          uuid REFERENCES users,
  task_version           bigint NOT NULL,                        -- set by trigger
  occurred_at            timestamptz NOT NULL DEFAULT now(),
  CHECK ((action = 'set') = (note IS NOT NULL)),
  UNIQUE (task_id, task_version)
);
CREATE INDEX block_events_task ON block_events (task_id, seq);
CREATE INDEX block_events_subject ON block_events (subject_membership_id);
CREATE INDEX block_events_actor ON block_events (actor_user_id);

CREATE FUNCTION fill_block_event() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  t    tasks%ROWTYPE;
  prev block_events%ROWTYPE;
BEGIN
  IF NEW.actor_user_id IS NULL THEN
    RAISE EXCEPTION 'actor is required' USING ERRCODE = 'not_null_violation';
  END IF;
  SELECT * INTO t FROM tasks WHERE id = NEW.task_id FOR NO KEY UPDATE;
  SELECT * INTO prev FROM block_events WHERE task_id = NEW.task_id ORDER BY seq DESC LIMIT 1;
  IF NEW.action = 'set' AND (NOT t.is_blocked OR (FOUND AND prev.action = 'set')) THEN
    RAISE EXCEPTION 'set the task''s blocked flag first, and only on an unblocked task' USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.action = 'clear' AND (t.is_blocked OR NOT FOUND OR prev.action = 'clear') THEN
    RAISE EXCEPTION 'clear the task''s blocked flag first, and only on a blocked task' USING ERRCODE = 'check_violation';
  END IF;
  IF FOUND AND t.version <= prev.task_version THEN
    RAISE EXCEPTION 'raise the task version before recording a block event' USING ERRCODE = 'serialization_failure';
  END IF;
  NEW.subject_membership_id := t.assignee_membership_id;
  NEW.task_version := t.version;
  NEW.occurred_at := clock_timestamp();
  IF FOUND THEN NEW.occurred_at := greatest(NEW.occurred_at, prev.occurred_at); END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER block_events_fill BEFORE INSERT ON block_events FOR EACH ROW EXECUTE FUNCTION fill_block_event();

-- Approval of a block (DEC69). The task's own intern can never approve.
CREATE TABLE block_approvals (
  block_event_id  uuid PRIMARY KEY REFERENCES block_events,
  outcome         approval_outcome NOT NULL,
  actor_user_id   uuid REFERENCES users,
  occurred_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX block_approvals_actor ON block_approvals (actor_user_id);

CREATE FUNCTION check_block_approval() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE e block_events%ROWTYPE;
BEGIN
  IF NEW.actor_user_id IS NULL THEN
    RAISE EXCEPTION 'actor is required' USING ERRCODE = 'not_null_violation';
  END IF;
  SELECT * INTO e FROM block_events WHERE id = NEW.block_event_id;
  IF e.action <> 'set' THEN
    RAISE EXCEPTION 'only setting a block is approved' USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.actor_user_id = membership_user(e.subject_membership_id) THEN
    RAISE EXCEPTION 'an intern cannot approve a block on their own task' USING ERRCODE = 'insufficient_privilege';
  END IF;
  NEW.occurred_at := clock_timestamp();
  RETURN NEW;
END $$;
CREATE TRIGGER block_approvals_check BEFORE INSERT ON block_approvals
  FOR EACH ROW EXECUTE FUNCTION check_block_approval();

-- A block set by a mentor or administrator is approved in the same transaction (DEC69). Checked at commit.
CREATE FUNCTION check_block_set_approved() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.action = 'set'
     AND NEW.actor_user_id IS DISTINCT FROM membership_user(NEW.subject_membership_id)
     AND EXISTS (SELECT 1 FROM block_events WHERE id = NEW.id)
     AND NOT EXISTS (SELECT 1 FROM block_approvals WHERE block_event_id = NEW.id AND outcome = 'approved') THEN
    RAISE EXCEPTION 'a block set by a mentor or administrator is approved when set (DEC69)' USING ERRCODE = 'check_violation';
  END IF;
  RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER block_events_set_approved AFTER INSERT ON block_events
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_block_set_approved();

------------------------------------------------------------------------------------- scope changes, closure
CREATE TABLE scope_changes (
  id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  seq                    bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
  task_id                uuid NOT NULL REFERENCES tasks,
  subject_membership_id  uuid NOT NULL REFERENCES memberships,   -- set by trigger
  actor_user_id          uuid REFERENCES users,
  task_version           bigint NOT NULL,                        -- set by trigger
  occurred_at            timestamptz NOT NULL DEFAULT now(),
  UNIQUE (task_id, task_version)
);
CREATE INDEX scope_changes_subject ON scope_changes (subject_membership_id);
CREATE INDEX scope_changes_actor ON scope_changes (actor_user_id);

-- Abandoned tasks (DEC81). One closure per task; the note is required.
CREATE TABLE task_closures (
  task_id                uuid PRIMARY KEY REFERENCES tasks,
  note                   text NOT NULL CHECK (length(btrim(note)) BETWEEN 1 AND 2000),
  subject_membership_id  uuid NOT NULL REFERENCES memberships,   -- set by trigger
  actor_user_id          uuid REFERENCES users,
  task_version           bigint NOT NULL,                        -- set by trigger
  occurred_at            timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX task_closures_subject ON task_closures (subject_membership_id);
CREATE INDEX task_closures_actor ON task_closures (actor_user_id);

-- Shared filler for text edits, scope changes and closures.
-- Scope changes and closures belong to mentors and administrators, never to the task's own intern (ADR-07).
CREATE FUNCTION fill_task_event() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE t tasks%ROWTYPE;
BEGIN
  IF NEW.actor_user_id IS NULL THEN
    RAISE EXCEPTION 'actor is required' USING ERRCODE = 'not_null_violation';
  END IF;
  SELECT * INTO t FROM tasks WHERE id = NEW.task_id FOR NO KEY UPDATE;
  IF TG_TABLE_NAME = 'task_closures' THEN
    IF t.closed_at IS NULL THEN
      RAISE EXCEPTION 'set the task''s closed_at first' USING ERRCODE = 'check_violation';
    END IF;
    IF (SELECT is_terminal FROM workflow_columns WHERE id = t.column_id) THEN
      RAISE EXCEPTION 'a task in a terminal column is finished and cannot be abandoned' USING ERRCODE = 'check_violation';
    END IF;
  ELSIF t.closed_at IS NOT NULL THEN
    RAISE EXCEPTION 'task % is closed', t.id USING ERRCODE = 'check_violation';
  END IF;
  IF TG_TABLE_NAME IN ('scope_changes', 'task_closures')
     AND NEW.actor_user_id = membership_user(t.assignee_membership_id) THEN
    RAISE EXCEPTION 'only a mentor or administrator can do this, not the task''s own intern'
      USING ERRCODE = 'insufficient_privilege';
  END IF;
  NEW.subject_membership_id := t.assignee_membership_id;
  NEW.task_version := t.version;
  NEW.occurred_at := clock_timestamp();
  RETURN NEW;
END $$;
CREATE TRIGGER task_edits_fill BEFORE INSERT ON task_edits FOR EACH ROW EXECUTE FUNCTION fill_task_event();
CREATE TRIGGER scope_changes_fill BEFORE INSERT ON scope_changes FOR EACH ROW EXECUTE FUNCTION fill_task_event();
CREATE TRIGGER task_closures_fill BEFORE INSERT ON task_closures FOR EACH ROW EXECUTE FUNCTION fill_task_event();

---------------------------------------------------------------------- no change to a task without its event
-- At commit, for every insert and every version change of a task: each thing that changed has the event
-- row that records it, at that task version. A version that changed nothing visible still needs an event.
CREATE FUNCTION check_task_change_recorded() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  actual   text[] := ARRAY[]::text[];
  recorded text[];
BEGIN
  IF NOT EXISTS (SELECT 1 FROM tasks WHERE id = NEW.id) THEN RETURN NULL; END IF;

  IF TG_OP = 'INSERT' THEN
    IF NOT EXISTS (SELECT 1 FROM transitions WHERE task_id = NEW.id AND kind = 'enter' AND task_version = 1) THEN
      RAISE EXCEPTION 'task % column has no matching transition (enter event missing)', NEW.id USING ERRCODE = 'check_violation';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM task_assignments WHERE task_id = NEW.id AND task_version = 1) THEN
      RAISE EXCEPTION 'task % assignee has no matching assignment row', NEW.id USING ERRCODE = 'check_violation';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM task_tag_events WHERE task_id = NEW.id AND task_version = 1 AND action = 'add') THEN
      RAISE EXCEPTION 'task % needs at least one skill tag', NEW.id USING ERRCODE = 'check_violation';
    END IF;
    RETURN NULL;
  END IF;

  IF NEW.version = OLD.version THEN RETURN NULL; END IF;   -- reordering, or retention emptying a link

  IF (NEW.column_id <> OLD.column_id OR NEW.workflow_version_id <> OLD.workflow_version_id)
     AND NOT EXISTS (SELECT 1 FROM transitions WHERE task_id = NEW.id AND task_version = NEW.version
                     AND to_column_id = NEW.column_id AND workflow_version_id = NEW.workflow_version_id) THEN
    RAISE EXCEPTION 'task % column has no matching transition at version %', NEW.id, NEW.version USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.assignee_membership_id <> OLD.assignee_membership_id
     AND NOT EXISTS (SELECT 1 FROM task_assignments WHERE task_id = NEW.id AND task_version = NEW.version
                     AND membership_id = NEW.assignee_membership_id) THEN
    RAISE EXCEPTION 'task % assignee has no matching assignment row at version %', NEW.id, NEW.version USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.is_blocked <> OLD.is_blocked
     AND NOT EXISTS (SELECT 1 FROM block_events WHERE task_id = NEW.id AND task_version = NEW.version
                     AND action = (CASE WHEN NEW.is_blocked THEN 'set' ELSE 'clear' END)::block_action) THEN
    RAISE EXCEPTION 'task % blocked flag has no matching block event at version %', NEW.id, NEW.version USING ERRCODE = 'check_violation';
  END IF;
  IF NEW.closed_at IS NOT NULL AND OLD.closed_at IS NULL
     AND NOT EXISTS (SELECT 1 FROM task_closures WHERE task_id = NEW.id AND task_version = NEW.version) THEN
    RAISE EXCEPTION 'task % closure has no matching closure row', NEW.id USING ERRCODE = 'check_violation';
  END IF;

  IF NEW.title <> OLD.title THEN actual := actual || 'title'::text; END IF;
  IF NEW.description <> OLD.description THEN actual := actual || 'description'::text; END IF;
  IF NEW.external_ref IS DISTINCT FROM OLD.external_ref THEN actual := actual || 'external_ref'::text; END IF;
  IF NEW.time_allowance_minutes IS DISTINCT FROM OLD.time_allowance_minutes THEN actual := actual || 'time_allowance'::text; END IF;
  SELECT changed INTO recorded FROM task_edits WHERE task_id = NEW.id AND task_version = NEW.version;
  IF NOT (coalesce(recorded, ARRAY[]::text[]) @> actual AND coalesce(recorded, ARRAY[]::text[]) <@ actual) THEN
    RAISE EXCEPTION 'task % text change at version % needs a task_edits row naming exactly %', NEW.id, NEW.version, actual
      USING ERRCODE = 'check_violation';
  END IF;

  IF NOT EXISTS (SELECT 1 FROM transitions      WHERE task_id = NEW.id AND task_version = NEW.version)
     AND NOT EXISTS (SELECT 1 FROM task_assignments WHERE task_id = NEW.id AND task_version = NEW.version)
     AND NOT EXISTS (SELECT 1 FROM block_events     WHERE task_id = NEW.id AND task_version = NEW.version)
     AND NOT EXISTS (SELECT 1 FROM task_closures    WHERE task_id = NEW.id AND task_version = NEW.version)
     AND NOT EXISTS (SELECT 1 FROM task_edits       WHERE task_id = NEW.id AND task_version = NEW.version)
     AND NOT EXISTS (SELECT 1 FROM scope_changes    WHERE task_id = NEW.id AND task_version = NEW.version)
     AND NOT EXISTS (SELECT 1 FROM task_tag_events  WHERE task_id = NEW.id AND task_version = NEW.version) THEN
    RAISE EXCEPTION 'task % version % has no event', NEW.id, NEW.version USING ERRCODE = 'check_violation';
  END IF;
  RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER tasks_change_recorded AFTER INSERT OR UPDATE ON tasks
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_task_change_recorded();

---------------------------------------------------------------------------------------------------- views
-- Block intervals: each set paired with the next clear, or with the closure of an abandoned task,
-- with its approval (DEC49, DEC69, DEC81).
CREATE VIEW block_intervals AS
SELECT s.id AS block_event_id, s.task_id, s.subject_membership_id, s.note,
       s.occurred_at AS started_at, coalesce(c.occurred_at, x.occurred_at) AS ended_at,
       a.outcome AS approval, a.actor_user_id AS approved_by, a.occurred_at AS approved_at
FROM block_events s
LEFT JOIN LATERAL (
  SELECT occurred_at FROM block_events c
  WHERE c.task_id = s.task_id AND c.seq > s.seq AND c.action = 'clear'
  ORDER BY c.seq LIMIT 1
) c ON true
LEFT JOIN task_closures x ON x.task_id = s.task_id
LEFT JOIN block_approvals a ON a.block_event_id = s.id
WHERE s.action = 'set';

-- State of every reason: final, pending, confirmed, rejected, or cancelled by an undo (plan 3.3).
CREATE VIEW reason_status AS
SELECT r.id AS reason_record_id, r.transition_id, r.subject_membership_id, r.code_id, r.list_used,
       CASE
         WHEN u.undone_transition_id IS NOT NULL THEN 'cancelled'
         WHEN NOT r.needs_confirmation THEN 'final'
         WHEN rc.id IS NULL THEN 'pending'
         ELSE rc.outcome::text
       END AS status,
       coalesce(rc.replacement_code_id, r.code_id) AS effective_code_id,
       rc.actor_user_id AS settled_by, rc.occurred_at AS settled_at
FROM reason_records r
LEFT JOIN reason_confirmations rc ON rc.reason_record_id = r.id
LEFT JOIN transition_undos u ON u.undone_transition_id = r.transition_id;
