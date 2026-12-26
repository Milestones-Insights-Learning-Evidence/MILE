-- Database roles for MILE (plan 4.6, db/SCHEMA.md).
--
-- Run ONCE, by a role with CREATEROLE and CREATEDB (on a managed PostgreSQL service, its admin user),
-- before the first migration. No superuser rights are needed.
--
--   psql -v migrator_password=... -v app_password=... -v retention_password=... -v backup_password=... -f db/roles.sql
--
-- Four login roles, one per job (plan 4.6):
--   mile_migrator       owns the database and every table; runs `migrate` and `restore`. `serve` refuses to start as it.
--   mile_app            the running server; member of mile_runtime.
--   mile_retention_job  the retention process; member of mile_retention, the only role allowed to delete evidence.
--   mile_backup_job     the `backup` command; member of mile_backup, which can read everything and change nothing.
--
-- Never make mile_app a member of mile_retention: the append-only triggers check that membership.

CREATE ROLE mile_runtime NOLOGIN;
CREATE ROLE mile_retention NOLOGIN;
CREATE ROLE mile_backup NOLOGIN;

CREATE ROLE mile_migrator LOGIN PASSWORD :'migrator_password';
CREATE ROLE mile_app LOGIN PASSWORD :'app_password' IN ROLE mile_runtime;
CREATE ROLE mile_retention_job LOGIN PASSWORD :'retention_password' IN ROLE mile_retention;
CREATE ROLE mile_backup_job LOGIN PASSWORD :'backup_password' IN ROLE mile_backup;

-- PostgreSQL 16 requires the creator to be able to SET ROLE to a database's owner.
GRANT mile_migrator TO CURRENT_USER;
CREATE DATABASE mile OWNER mile_migrator ENCODING 'UTF8' TEMPLATE template0;

-- Only these roles may connect, and none of them may create temporary objects.
-- A database restored under a new name needs these three statements again: pg_dump does not carry them.
SET ROLE mile_migrator;
REVOKE ALL ON DATABASE mile FROM PUBLIC;
GRANT CONNECT ON DATABASE mile TO mile_runtime, mile_retention, mile_backup;
RESET ROLE;

REVOKE mile_migrator FROM CURRENT_USER;

-- Migration 0001, run by mile_migrator as the database owner, revokes all PUBLIC rights on the schema.
