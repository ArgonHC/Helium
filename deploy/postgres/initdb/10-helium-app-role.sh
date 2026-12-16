#!/bin/sh
# Runs once, when the PostgreSQL data directory is initialised.
#
# Creates the least-privileged login role "helium_app" used by the Helium
# server at runtime. Schema objects are owned by POSTGRES_USER (used only by
# the migration job); migration 000001 grants helium_app DML rights and
# append-only access to the audit log.
set -eu

: "${POSTGRES_APP_PASSWORD:?POSTGRES_APP_PASSWORD must be set}"

psql -v ON_ERROR_STOP=1 \
	--username "$POSTGRES_USER" \
	--dbname "$POSTGRES_DB" \
	--set=app_password="$POSTGRES_APP_PASSWORD" \
	--set=db_name="$POSTGRES_DB" <<'SQL'
SELECT 'CREATE ROLE helium_app LOGIN'
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'helium_app')
\gexec
ALTER ROLE helium_app WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS
	CONNECTION LIMIT 150 PASSWORD :'app_password';
REVOKE ALL ON DATABASE :"db_name" FROM PUBLIC;
GRANT CONNECT, TEMPORARY ON DATABASE :"db_name" TO helium_app;
SQL
