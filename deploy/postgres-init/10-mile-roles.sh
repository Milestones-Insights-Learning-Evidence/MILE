#!/usr/bin/env bash
# Development only: creates the MILE roles and the empty `mile` database on the first start of
# the PostgreSQL container in deploy/docker-compose.yml, by running db/roles.sql exactly as an
# operator would (see the header of db/roles.sql).
#
# The official postgres image runs this file from /docker-entrypoint-initdb.d once, when the data
# directory is empty, while a temporary server listens on its local socket only. It sources the
# file when it is not executable (a fresh Linux checkout) and executes it otherwise, so the file
# sets no shell options and calls no `exit`: under either, a failure stops the initialisation.
#
# The passwords are the well-known development values set in deploy/docker-compose.yml. They
# protect nothing and must never be used outside a local workstation.

: "${MILE_DEV_MIGRATOR_PASSWORD:?set in deploy/docker-compose.yml}"
: "${MILE_DEV_APP_PASSWORD:?set in deploy/docker-compose.yml}"
: "${MILE_DEV_RETENTION_PASSWORD:?set in deploy/docker-compose.yml}"
: "${MILE_DEV_BACKUP_PASSWORD:?set in deploy/docker-compose.yml}"

echo "mile: creating the MILE roles and the empty mile database (db/roles.sql)"
psql -X -q -v ON_ERROR_STOP=1 \
  --username "${POSTGRES_USER:-postgres}" --dbname postgres \
  -v migrator_password="$MILE_DEV_MIGRATOR_PASSWORD" \
  -v app_password="$MILE_DEV_APP_PASSWORD" \
  -v retention_password="$MILE_DEV_RETENTION_PASSWORD" \
  -v backup_password="$MILE_DEV_BACKUP_PASSWORD" \
  -f /mile/db/roles.sql
