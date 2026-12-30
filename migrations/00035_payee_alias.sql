-- +goose Up

-- A name above payees: those whose name begins with one of the starts are shown and added up together. It is
-- the family's, as a category is, and holds no payee: who is in it is found on reading, among those that the
-- reader sees. It goes with its space, so purge_space needs no change.
CREATE TABLE talent.payee_alias (
  space_id    uuid   NOT NULL REFERENCES talent.space ON DELETE CASCADE,
  id          uuid   NOT NULL,
  name        text   NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
  -- As internal/ledger.labelKey writes them. One start is in one alias: the server checks it, under the
  -- lock of the space.
  starts      text[] NOT NULL CHECK (cardinality(starts) BETWEEN 1 AND 20),
  category_id uuid,
  PRIMARY KEY (space_id, id),
  FOREIGN KEY (space_id, category_id) REFERENCES talent.category ON DELETE SET NULL (category_id)
);
CREATE INDEX ON talent.payee_alias (space_id, category_id) WHERE category_id IS NOT NULL;
ALTER TABLE talent.payee_alias ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
GRANT SELECT, INSERT, DELETE ON talent.payee_alias TO talent_app;
GRANT UPDATE (name, starts, category_id) ON talent.payee_alias TO talent_app;
CREATE POLICY member ON talent.payee_alias TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND talent.is_member());

-- What a person no longer wants proposed. Theirs alone: a start may come from a payee that only they see.
CREATE TABLE talent.payee_alias_refused (
  space_id uuid NOT NULL,
  owner_id uuid NOT NULL,
  start    text NOT NULL CHECK (char_length(start) BETWEEN 1 AND 200),
  PRIMARY KEY (space_id, owner_id, start),
  FOREIGN KEY (space_id, owner_id) REFERENCES talent.membership ON DELETE CASCADE
);
ALTER TABLE talent.payee_alias_refused ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
GRANT SELECT, INSERT, DELETE ON talent.payee_alias_refused TO talent_app;
CREATE POLICY own ON talent.payee_alias_refused TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND owner_id = nullif(current_setting('app.user_id', true), '')::uuid AND talent.is_member());
