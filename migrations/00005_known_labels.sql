-- +goose Up

-- What the family knows about the texts of banks: a whole name, or a word found in one, and its
-- category. It comes only from what a member hands in, never from an operation: every member
-- reads it, and a name learnt from a private account would betray it. Not in the history.
CREATE TABLE talent.known_label (
  space_id    uuid    NOT NULL REFERENCES talent.space,
  kind        text    NOT NULL CHECK (kind IN ('name', 'word')),
  -- The direction of a name; a word goes by its category.
  sense       text    NOT NULL CHECK (sense IN ('expense', 'income', 'both')),
  -- As internal/ledger.labelKey writes it.
  label       text    NOT NULL CHECK (char_length(label) BETWEEN 1 AND 200),
  -- As the file or the person wrote it: camt-csv compares the exact text.
  written     text    NOT NULL CHECK (char_length(written) BETWEEN 1 AND 400),
  category_id uuid    NOT NULL,
  -- Of two words found in a text, the lower one counts.
  position    integer NOT NULL,
  PRIMARY KEY (space_id, kind, sense, label),
  FOREIGN KEY (space_id, category_id) REFERENCES talent.category ON DELETE CASCADE
);
CREATE INDEX ON talent.known_label (space_id, category_id);

GRANT SELECT, INSERT, DELETE ON talent.known_label TO talent_app;
GRANT UPDATE (written, category_id, position) ON talent.known_label TO talent_app;
ALTER TABLE talent.known_label ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
CREATE POLICY member ON talent.known_label TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND talent.is_member());
