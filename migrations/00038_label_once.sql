-- +goose Up

-- A category that a person gave "just this once": that name and it are not proposed again, to anyone. It is the
-- family's, as the known names are. The rows go with their category, so purge_space needs no change.
CREATE TABLE talent.label_once (
  space_id    uuid NOT NULL REFERENCES talent.space,
  sense       text NOT NULL CHECK (sense IN ('expense', 'income')),
  -- As known_label.label.
  label       text NOT NULL CHECK (char_length(label) BETWEEN 1 AND 200),
  category_id uuid NOT NULL,
  PRIMARY KEY (space_id, sense, label, category_id),
  FOREIGN KEY (space_id, category_id) REFERENCES talent.category ON DELETE CASCADE
);
CREATE INDEX ON talent.label_once (space_id, category_id);

GRANT SELECT, INSERT, DELETE ON talent.label_once TO talent_app;
ALTER TABLE talent.label_once ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
CREATE POLICY member ON talent.label_once TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND talent.is_member());
