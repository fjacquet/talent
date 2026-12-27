-- +goose Up

-- Taking over the history of another application: its export makes plain operations, which this marks,
-- so that the statements imported afterwards link to them in lots, the same export given again adds
-- nothing, and what no statement holds can be listed. No key to the operation: one that is deleted and
-- brought back by an undo keeps its mark, and a mark without its operation counts for nothing.
CREATE TABLE talent.history_entry (
  space_id     uuid NOT NULL REFERENCES talent.space,
  operation_id uuid NOT NULL,
  account_id   uuid NOT NULL,
  import_id    uuid NOT NULL,
  -- Of the row of the file, as that of a bank line.
  fingerprint  text NOT NULL CHECK (fingerprint ~ '^row:1:.'),
  -- account_id is in the key so that a guess about a hidden pair fails as any other.
  PRIMARY KEY (space_id, operation_id, account_id),
  FOREIGN KEY (space_id, account_id) REFERENCES talent.account ON DELETE CASCADE,
  FOREIGN KEY (space_id, import_id) REFERENCES talent.import
);
CREATE INDEX ON talent.history_entry (space_id, account_id);
CREATE INDEX ON talent.history_entry (space_id, import_id);

CREATE TRIGGER own_import BEFORE INSERT ON talent.history_entry
  FOR EACH ROW EXECUTE FUNCTION talent.check_own_import();

GRANT SELECT, INSERT, DELETE ON talent.history_entry TO talent_app;

ALTER TABLE talent.history_entry ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;

CREATE POLICY read ON talent.history_entry FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint)));
CREATE POLICY add ON talent.history_entry FOR INSERT TO talent_app
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint))
    AND EXISTS (SELECT FROM talent.operation o WHERE o.space_id = history_entry.space_id
      AND o.id = history_entry.operation_id AND o.account_id = history_entry.account_id));
CREATE POLICY remove ON talent.history_entry FOR DELETE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));

-- Thousands of rows written at once leave the planner without statistics until autovacuum passes, and
-- the next file, a statement over a history, then reads whole tables once per row (restore_analyze
-- does the same after a restore).
GRANT MAINTAIN ON talent.payee, talent.history_entry TO talent_policy;
-- +goose StatementBegin
CREATE FUNCTION talent.import_analyze() RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
BEGIN
  IF is_member() THEN
    ANALYZE operation, split, payee, bank_line, allocation, history_entry;
  END IF;
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION talent.import_analyze() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.import_analyze() TO talent_app;
ALTER FUNCTION talent.import_analyze() OWNER TO talent_policy;
