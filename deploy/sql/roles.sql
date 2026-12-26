-- Roles and database of Talent. Run by a superuser; safe to run again.
--   psql -v owner_password=... -v app_password=... -v auth_password=... -v backup_password=... -f roles.sql
-- Touches only the talent database and the talent_* roles.
\set ON_ERROR_STOP on

-- Keeps the passwords below out of the server log of a shared instance.
SET log_statement = 'none';
SET log_min_error_statement = 'panic';

SELECT format('CREATE ROLE %I', r)
FROM unnest(ARRAY['talent_owner', 'talent_app', 'talent_auth', 'talent_policy', 'talent_backup']) AS r
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = r) \gexec

ALTER ROLE talent_owner  LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS PASSWORD :'owner_password';
ALTER ROLE talent_app    LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS PASSWORD :'app_password';
ALTER ROLE talent_auth   LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS PASSWORD :'auth_password';
ALTER ROLE talent_policy NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE BYPASSRLS;
ALTER ROLE talent_backup LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE BYPASSRLS PASSWORD :'backup_password';

-- Set on the roles, not the database: CREATE DATABASE ... TEMPLATE drops per-database settings.
ALTER ROLE talent_owner  SET search_path = talent;
ALTER ROLE talent_app    SET search_path = talent;
ALTER ROLE talent_auth   SET search_path = talent;
ALTER ROLE talent_backup SET search_path = talent;

-- Lets the owner hand its access-check functions over to talent_policy.
GRANT talent_policy TO talent_owner;
GRANT pg_read_all_data TO talent_backup;

SELECT 'CREATE DATABASE talent' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'talent') \gexec
ALTER DATABASE talent OWNER TO talent_owner;
REVOKE CONNECT ON DATABASE talent FROM PUBLIC;
GRANT CONNECT ON DATABASE talent TO talent_owner, talent_app, talent_auth, talent_backup;

\connect talent
-- An instance upgraded from before PostgreSQL 15 can still let anyone create here.
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
