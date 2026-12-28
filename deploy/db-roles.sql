-- Login roles of a webkit database, least privilege (SEC-14). Run ONCE as a superuser (or the managed service's master
-- user), connected to the new, empty database of the app:
--   psql "<superuser URL>/webkit" -v ON_ERROR_STOP=1 -v migrate_password=... -v app_password=... -f deploy/db-roles.sql
-- Then WEBKIT_DB_MIGRATE_URL logs in as webkit_migrate (DDL; only the migrate Job and the partitions CronJob) and
-- WEBKIT_DB_URL as webkit_login (DML, cannot change or delete audit events). CI runs the real E2E suite and the API
-- fuzzing with these same roles. Needs PostgreSQL 16+.
\set ON_ERROR_STOP 1
SELECT 'CREATE ROLE webkit_app NOLOGIN' WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'webkit_app') \gexec
SELECT 'CREATE ROLE webkit_privacy NOLOGIN' WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'webkit_privacy') \gexec
SELECT 'CREATE ROLE webkit_migrate' WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'webkit_migrate') \gexec
SELECT 'CREATE ROLE webkit_login' WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'webkit_login') \gexec
-- CREATEROLE: `migrate` creates one login role per compiled plugin (docs/en/guides/plugin-isolation.md).
ALTER ROLE webkit_migrate LOGIN CREATEROLE PASSWORD :'migrate_password';
ALTER ROLE webkit_login LOGIN PASSWORD :'app_password';
GRANT webkit_app TO webkit_login;
-- The audit anonymisation job runs as webkit_privacy (SET LOCAL ROLE) when WEBKIT_DB_PRIVACY_URL is unset. INHERIT
-- FALSE: the app login gets none of that role's privileges outside that explicit switch.
GRANT webkit_privacy TO webkit_login WITH INHERIT FALSE, SET TRUE;
SELECT format('ALTER DATABASE %I OWNER TO webkit_migrate', current_database()) \gexec
-- PostgreSQL 16+: plugin roles somebody else created earlier on this server need ADMIN OPTION for the migrate role.
SELECT format('GRANT %I TO webkit_migrate WITH ADMIN OPTION', rolname) FROM pg_roles WHERE rolname LIKE 'webkit\_plugin\_%' \gexec
