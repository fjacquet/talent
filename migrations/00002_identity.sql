-- +goose Up

-- talent_auth owns every step before and around identity: it decides who someone is.
-- talent_app decides nothing about that; it reads its own space only.

CREATE TABLE talent.app_user (
  id         uuid        PRIMARY KEY,
  name       text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE talent.space (
  id         uuid   PRIMARY KEY,
  name       text   NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
  timezone   text   NOT NULL,
  last_seq   bigint NOT NULL DEFAULT 0,
  generation bigint NOT NULL DEFAULT 1
);

CREATE TABLE talent.membership (
  space_id uuid NOT NULL REFERENCES talent.space,
  user_id  uuid NOT NULL REFERENCES talent.app_user,
  role     text NOT NULL CHECK (role IN ('admin', 'member')),
  PRIMARY KEY (space_id, user_id)
);
CREATE INDEX ON talent.membership (user_id);

CREATE TABLE talent.credential (
  id           bytea       PRIMARY KEY,
  user_id      uuid        NOT NULL REFERENCES talent.app_user,
  data         jsonb       NOT NULL,
  device       text        NOT NULL,
  created_at   timestamptz NOT NULL,
  last_used_at timestamptz NOT NULL
);
CREATE INDEX ON talent.credential (user_id);

CREATE TABLE talent.recovery_code (
  hash    bytea PRIMARY KEY,
  user_id uuid  NOT NULL REFERENCES talent.app_user
);
CREATE INDEX ON talent.recovery_code (user_id);

CREATE TABLE talent.session (
  id          uuid        PRIMARY KEY,
  token_hash  bytea       NOT NULL UNIQUE,
  user_id     uuid        NOT NULL REFERENCES talent.app_user,
  device      text        NOT NULL,
  -- The key that opened it; none for a recovery code until it adds one.
  credential_id bytea,
  -- Opened with a recovery code: only good for adding a key.
  limited     boolean     NOT NULL,
  created_at  timestamptz NOT NULL,
  used_at     timestamptz NOT NULL,
  verified_at timestamptz NOT NULL,
  expires_at  timestamptz NOT NULL
);
CREATE INDEX ON talent.session (user_id);

CREATE TABLE talent.ceremony (
  token_hash bytea       PRIMARY KEY,
  kind       text        NOT NULL,
  data       jsonb       NOT NULL,
  expires_at timestamptz NOT NULL
);

-- space: a new space. member: joins space_id, given by created_by. recovery: new keys for user_id.
CREATE TABLE talent.invitation (
  token_hash bytea       PRIMARY KEY,
  kind       text        NOT NULL CHECK (kind IN ('space', 'member', 'recovery')),
  space_id   uuid        REFERENCES talent.space,
  created_by uuid        REFERENCES talent.app_user,
  user_id    uuid        REFERENCES talent.app_user,
  expires_at timestamptz NOT NULL,
  used_at    timestamptz,
  CHECK ((kind = 'member') = (space_id IS NOT NULL)),
  CHECK ((kind = 'member') = (created_by IS NOT NULL)),
  CHECK ((kind = 'recovery') = (user_id IS NOT NULL))
);

ALTER TABLE talent.app_user      ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.space         ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.membership    ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.credential    ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.recovery_code ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.session       ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.ceremony      ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.invitation    ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;

GRANT SELECT, INSERT ON talent.app_user, talent.space, talent.membership TO talent_auth;
GRANT SELECT, INSERT, UPDATE, DELETE ON talent.credential, talent.recovery_code, talent.session,
  talent.ceremony, talent.invitation TO talent_auth;
GRANT SELECT ON talent.app_user, talent.space, talent.membership TO talent_app;
GRANT SELECT ON talent.membership TO talent_policy;

CREATE POLICY auth ON talent.app_user      TO talent_auth USING (true) WITH CHECK (true);
CREATE POLICY auth ON talent.space         TO talent_auth USING (true) WITH CHECK (true);
CREATE POLICY auth ON talent.membership    TO talent_auth USING (true) WITH CHECK (true);
CREATE POLICY auth ON talent.credential    TO talent_auth USING (true) WITH CHECK (true);
CREATE POLICY auth ON talent.recovery_code TO talent_auth USING (true) WITH CHECK (true);
CREATE POLICY auth ON talent.session       TO talent_auth USING (true) WITH CHECK (true);
CREATE POLICY auth ON talent.ceremony      TO talent_auth USING (true) WITH CHECK (true);
CREATE POLICY auth ON talent.invitation    TO talent_auth USING (true) WITH CHECK (true);

-- SECURITY DEFINER: a policy on membership that read membership would recurse.
-- +goose StatementBegin
CREATE FUNCTION talent.is_member() RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  SELECT EXISTS (
    SELECT FROM membership
    WHERE space_id = nullif(current_setting('app.space_id', true), '')::uuid
      AND user_id  = nullif(current_setting('app.user_id',  true), '')::uuid)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION talent.is_member() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.is_member() TO talent_app;
ALTER FUNCTION talent.is_member() OWNER TO talent_policy;

CREATE POLICY member_read ON talent.space FOR SELECT TO talent_app
  USING (id = nullif(current_setting('app.space_id', true), '')::uuid AND talent.is_member());
CREATE POLICY member_read ON talent.membership FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND talent.is_member());
-- The names of the people in the current space, and of nobody else.
CREATE POLICY member_read ON talent.app_user FOR SELECT TO talent_app
  USING (talent.is_member() AND EXISTS (
    SELECT FROM talent.membership m
    WHERE m.user_id = app_user.id AND m.space_id = nullif(current_setting('app.space_id', true), '')::uuid));
