-- +goose Up

-- A personal token opens /mcp, in reading, as one person in one family. Like a session it is talent_auth's
-- alone, and only its hash is kept. It goes with the membership, so also with the family and the account.
CREATE TABLE talent.access_token (
  id         uuid        PRIMARY KEY,
  token_hash bytea       NOT NULL UNIQUE,
  user_id    uuid        NOT NULL,
  space_id   uuid        NOT NULL,
  name       text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
  created_at timestamptz NOT NULL,
  used_at    timestamptz,
  expires_at timestamptz NOT NULL,
  FOREIGN KEY (space_id, user_id) REFERENCES talent.membership ON DELETE CASCADE
);
CREATE INDEX ON talent.access_token (user_id);
CREATE INDEX ON talent.access_token (space_id, user_id);

ALTER TABLE talent.access_token ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
GRANT SELECT, INSERT, UPDATE, DELETE ON talent.access_token TO talent_auth;
CREATE POLICY auth ON talent.access_token TO talent_auth USING (true) WITH CHECK (true);
