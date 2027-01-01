-- +goose Up

-- The demonstration family starts again every night, on a server that holds real families too: its time
-- is up at once, and purge_space erases it as any other. The id is written here (see internal/auth/demo.go),
-- so that nothing can hurry the end of another family.
-- +goose StatementBegin
CREATE FUNCTION talent.expire_demo() RETURNS void
LANGUAGE sql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  UPDATE space SET deleted_at = now() - interval '721 hours' WHERE id = '01900000-0000-7000-8000-000000000001'
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION talent.expire_demo() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.expire_demo() TO talent_auth;
ALTER FUNCTION talent.expire_demo() OWNER TO talent_policy;
