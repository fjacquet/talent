-- Roles and database of Talent. Run by a superuser; safe to run again.
-- Needs the psql variables owner_password, app_password, auth_password and backup_password.
-- Set them on standard input, never with -v: ps shows a command line to every user of the host.
-- README.md has the command.
-- Touches only the talent database and the talent_* roles.
\set ON_ERROR_STOP on

-- Keeps the passwords below out of the server log of a shared instance.
SET log_statement = 'none';
SET log_min_error_statement = 'panic';
SET log_min_duration_statement = -1;
SET log_min_duration_sample = -1;
SET log_transaction_sample_rate = 0;
-- Same for pg_stat_statements, which keeps the text of utility statements. Harmless if not loaded.
SET pg_stat_statements.track_utility = off;

SELECT format('CREATE ROLE %I', r)
FROM unnest(ARRAY['talent_owner', 'talent_app', 'talent_auth', 'talent_policy', 'talent_backup']) AS r
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = r) \gexec

ALTER ROLE talent_owner  LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD :'owner_password';
ALTER ROLE talent_app    LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD :'app_password';
ALTER ROLE talent_auth   LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD :'auth_password';
ALTER ROLE talent_policy NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION BYPASSRLS;
ALTER ROLE talent_backup LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION BYPASSRLS PASSWORD :'backup_password';

-- Set on the roles, not the database: CREATE DATABASE ... TEMPLATE drops per-database settings.
ALTER ROLE talent_owner  SET search_path = talent;
ALTER ROLE talent_app    SET search_path = talent;
ALTER ROLE talent_auth   SET search_path = talent;
ALTER ROLE talent_backup SET search_path = talent;

-- Lets the owner hand its access-check functions over to talent_policy.
GRANT talent_policy TO talent_owner;

SELECT 'CREATE DATABASE talent' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'talent') \gexec
ALTER DATABASE talent OWNER TO talent_owner;
REVOKE CONNECT ON DATABASE talent FROM PUBLIC;
GRANT CONNECT ON DATABASE talent TO talent_owner, talent_app, talent_auth, talent_backup;

\connect talent
-- An instance upgraded from before PostgreSQL 15 does not give public to the database owner,
-- and goose creates its version table there.
GRANT CREATE ON SCHEMA public TO talent_owner;
-- An instance upgraded from before PostgreSQL 15 can still let anyone create here.
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
