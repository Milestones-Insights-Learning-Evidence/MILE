-- 0001 Foundation: role check, types, shared trigger functions.
-- Plan v4.0 Phase 2; ADR-07; ADR-08. Tested on PostgreSQL 16, 17, 18 and 19 (O62).
-- No extensions, nothing needing superuser.

DO $$
BEGIN
  IF (SELECT count(*) FROM pg_roles WHERE rolname IN ('mile_runtime', 'mile_retention', 'mile_backup')) <> 3 THEN
    RAISE EXCEPTION 'roles mile_runtime, mile_retention and mile_backup must exist: run db/roles.sql first';
  END IF;
END $$;

REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO mile_runtime, mile_retention, mile_backup;

-- Retention classes (DEC62). Every table is listed in data_inventory with one of them.
CREATE TYPE retention_class AS ENUM ('working_evidence', 'review_record', 'account', 'operational', 'permanent');

CREATE TYPE account_state        AS ENUM ('active', 'deactivated');
CREATE TYPE mentor_action        AS ENUM ('add', 'remove');
CREATE TYPE tag_action           AS ENUM ('add', 'remove');
CREATE TYPE reason_flag          AS ENUM ('counts', 'does_not_count', 'partly_counts');   -- DEC13, DEC51
CREATE TYPE reason_list          AS ENUM ('intern', 'mentor');                             -- DEC11, DEC52
CREATE TYPE confirmation_outcome AS ENUM ('confirmed', 'rejected');                        -- DEC28, DEC53
CREATE TYPE transition_kind      AS ENUM ('enter', 'move', 'undo', 'remap');               -- ADR-07
CREATE TYPE block_action         AS ENUM ('set', 'clear');                                 -- DEC49
CREATE TYPE approval_outcome     AS ENUM ('approved', 'rejected');                         -- DEC69
CREATE TYPE job_state            AS ENUM ('pending', 'running', 'done', 'failed', 'cancelled');
CREATE TYPE erasure_cause        AS ENUM ('expiry', 'request');                            -- DEC7, DEC67

CREATE FUNCTION is_retention() RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT pg_has_role(current_user, 'mile_retention', 'MEMBER')
$$;

-- The database clock decides every event time (plan 3.6). Whatever the client sends is replaced.
-- clock_timestamp() is the time of the write itself, so a transaction that started early and waited
-- for a lock cannot record an event before the one it waited for.
CREATE FUNCTION set_db_time() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.occurred_at := clock_timestamp();
  RETURN NEW;
END $$;

-- Parents of immutable sets (workflow versions, reason code sets) are stamped with the transaction's
-- start time. Their children can be inserted only while that time still matches, which means only in
-- the transaction that created the parent. Afterwards the set is published and closed.
CREATE FUNCTION stamp_created() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.created_at := transaction_timestamp();
  RETURN NEW;
END $$;

-- Append-only guard (plan 4.4). Only the retention role may change or delete a row,
-- and its column grants limit an UPDATE to emptying author links (DEC61).
CREATE FUNCTION forbid_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF is_retention() THEN
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'table % is append-only', TG_TABLE_NAME USING ERRCODE = 'insufficient_privilege';
END $$;

-- Rows nobody may change or delete, the retention role included.
CREATE FUNCTION forbid_always() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'table % cannot be changed', TG_TABLE_NAME USING ERRCODE = 'insufficient_privilege';
END $$;

-- TRUNCATE skips row triggers, so it is refused outright on every table.
CREATE FUNCTION forbid_truncate() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'TRUNCATE is not allowed on %', TG_TABLE_NAME USING ERRCODE = 'insufficient_privilege';
END $$;

-- Helpers for this and every later migration. A test fails if a table lacks the no_truncate trigger.
CREATE FUNCTION add_no_truncate(t regclass) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  EXECUTE format('CREATE TRIGGER no_truncate BEFORE TRUNCATE ON %s FOR EACH STATEMENT EXECUTE FUNCTION forbid_truncate()', t);
END $$;

CREATE FUNCTION make_append_only(t regclass) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  EXECUTE format('CREATE TRIGGER append_only BEFORE UPDATE OR DELETE ON %s FOR EACH ROW EXECUTE FUNCTION forbid_change()', t);
END $$;

REVOKE EXECUTE ON FUNCTION add_no_truncate(regclass), make_append_only(regclass) FROM PUBLIC;

-- Applied migrations. `mile migrate` writes one row in the same transaction as each migration, this one
-- included, and refuses to run if an applied file has changed since (its SHA-256 differs) or if the
-- database holds a version the binary does not know. Nobody may change a row (0007).
CREATE TABLE schema_migrations (
  version     integer PRIMARY KEY CHECK (version > 0),
  name        text NOT NULL CHECK (name ~ '^[a-z0-9_]{1,64}$'),
  checksum    bytea NOT NULL CHECK (octet_length(checksum) = 32),
  applied_at  timestamptz NOT NULL DEFAULT clock_timestamp()
);
