-- Development only. Revokes every grant and drops the guard triggers.
DO $$
DECLARE r record;
BEGIN
  FOR r IN SELECT g.tgname, c.relname FROM pg_trigger g JOIN pg_class c ON c.oid = g.tgrelid
           JOIN pg_namespace n ON n.oid = c.relnamespace
           WHERE n.nspname = 'public' AND NOT g.tgisinternal
             AND g.tgname IN ('append_only', 'no_truncate', 'erasure_log_fixed', 'migrations_fixed', 'log_erasure') LOOP
    EXECUTE format('DROP TRIGGER %I ON %I', r.tgname, r.relname);
  END LOOP;
  FOR r IN SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
           WHERE n.nspname = 'public' AND c.relkind IN ('r', 'v', 'S') LOOP
    EXECUTE format('REVOKE ALL ON %I FROM mile_runtime, mile_retention, mile_backup', r.relname);
  END LOOP;
END $$;
