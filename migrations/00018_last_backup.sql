-- +goose Up

-- When the last copy left the server: one row, or none where no backup was ever made. It says nothing of
-- any family, so it is in no export and purge_space leaves it. A database restored from a copy says the
-- time of the copy before it.
CREATE TABLE talent.last_backup (
  one boolean PRIMARY KEY DEFAULT true CHECK (one),
  at  timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE talent.last_backup ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
-- Read with the profile of a signed-in person.
CREATE POLICY auth ON talent.last_backup FOR SELECT TO talent_auth USING (true);
GRANT SELECT ON talent.last_backup TO talent_auth;
GRANT SELECT, INSERT, UPDATE ON talent.last_backup TO talent_policy;

-- The only writing there is: the backup script, once the copy is sent.
CREATE FUNCTION talent.record_backup() RETURNS void
LANGUAGE sql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  INSERT INTO last_backup DEFAULT VALUES ON CONFLICT (one) DO UPDATE SET at = now()
$$;
REVOKE ALL ON FUNCTION talent.record_backup() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.record_backup() TO talent_backup;
ALTER FUNCTION talent.record_backup() OWNER TO talent_policy;
