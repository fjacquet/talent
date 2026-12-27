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
-- ANALYZE keeps a lock on these tables until the commit: another large import, of any family, waits for
-- it, and during a long restore, which holds the same one, may run out of its time.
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

-- Erasing a family takes its marks too: purge_space of 00013 with one line more.
GRANT SELECT, DELETE ON talent.history_entry TO talent_policy;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION talent.purge_space(p_space uuid) RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid;
  people uuid[];
BEGIN
  PERFORM require_read_committed();
  IF NOT pg_try_advisory_xact_lock(hashtextextended('talent:purge', 0)) THEN
    RETURN false;
  END IF;
  -- The lock on the row, then the condition again: a restore under way is waited for.
  SELECT id INTO sid FROM space WHERE id = p_space AND deleted_at <= now() - interval '720 hours' FOR UPDATE;
  IF sid IS NULL THEN
    RETURN false;
  END IF;
  -- Everyone the family speaks of, read before its history goes.
  people := ARRAY(
    SELECT user_id FROM membership WHERE space_id = sid
    UNION SELECT author FROM change_log WHERE space_id = sid
    UNION SELECT object_id FROM change_log WHERE space_id = sid AND object = 'membership'
    UNION SELECT created_by FROM operation WHERE space_id = sid
    UNION SELECT cleared_by FROM operation WHERE space_id = sid AND cleared_by IS NOT NULL
    UNION SELECT owner_id FROM payee WHERE space_id = sid
    UNION SELECT author FROM import WHERE space_id = sid
    UNION SELECT author FROM statement WHERE space_id = sid
    UNION SELECT author_done FROM statement WHERE space_id = sid AND author_done IS NOT NULL
    UNION SELECT author FROM allocation WHERE space_id = sid
    UNION SELECT author FROM merge WHERE space_id = sid);
  -- What refers to a row goes before it.
  DELETE FROM allocation      WHERE space_id = sid;
  DELETE FROM bank_line       WHERE space_id = sid;
  DELETE FROM import_row      WHERE space_id = sid;
  DELETE FROM import_account  WHERE space_id = sid;
  DELETE FROM history_entry   WHERE space_id = sid;
  DELETE FROM import          WHERE space_id = sid;
  DELETE FROM statement_tick  WHERE space_id = sid;
  DELETE FROM split           WHERE space_id = sid;
  DELETE FROM operation       WHERE space_id = sid;
  DELETE FROM statement       WHERE space_id = sid;
  DELETE FROM merge           WHERE space_id = sid;
  DELETE FROM logo            WHERE space_id = sid;
  DELETE FROM payee           WHERE space_id = sid;
  DELETE FROM known_label     WHERE space_id = sid;
  DELETE FROM known_site      WHERE space_id = sid;
  DELETE FROM category        WHERE space_id = sid;
  DELETE FROM change_log      WHERE space_id = sid;
  DELETE FROM account_view    WHERE space_id = sid;
  DELETE FROM account_access  WHERE space_id = sid;
  DELETE FROM account_private WHERE space_id = sid;
  DELETE FROM account         WHERE space_id = sid;
  DELETE FROM invitation      WHERE space_id = sid;
  DELETE FROM membership      WHERE space_id = sid;
  DELETE FROM space           WHERE id = sid;
  PERFORM forget_person(u) FROM unnest(people) u;
  RETURN true;
END $$;
-- +goose StatementEnd
