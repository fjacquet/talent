-- +goose Up

-- Import rules (IMP-9, reduced): « always file this text so ». Private to their author.
CREATE TABLE talent.import_rule (
  space_id    uuid    NOT NULL REFERENCES talent.space,
  id          uuid    NOT NULL,
  owner_id    uuid    NOT NULL,
  -- What the text of the bank or the payee contains.
  text        text    NOT NULL CHECK (char_length(text) BETWEEN 1 AND 200),
  sense       text    NOT NULL CHECK (sense IN ('expense', 'income')),
  -- Bounds of the amount without its sign, in one currency.
  min_amount  numeric CHECK (min_amount >= 0),
  max_amount  numeric CHECK (max_amount >= 0),
  currency    text    REFERENCES talent.currency,
  account_id  uuid,
  payee       text    NOT NULL DEFAULT '' CHECK (char_length(payee) <= 100),
  category_id uuid,
  excluded    boolean NOT NULL DEFAULT false,
  created_at  timestamptz NOT NULL DEFAULT clock_timestamp(),
  -- The number of the space when the rule was made, and those of the changes it wrote itself: what a
  -- person filed by hand after the rule is left as it is.
  since       bigint   NOT NULL,
  applied     bigint[] NOT NULL DEFAULT '{}',
  -- The merge that moved the rule to another category, for its undo.
  moved_from  uuid,
  moved_seq   bigint,
  PRIMARY KEY (space_id, id),
  CHECK ((currency IS NULL) = (min_amount IS NULL AND max_amount IS NULL)),
  CHECK (max_amount >= min_amount),
  CHECK (payee <> '' OR category_id IS NOT NULL OR excluded),
  FOREIGN KEY (space_id, owner_id) REFERENCES talent.membership ON DELETE CASCADE,
  FOREIGN KEY (space_id, account_id) REFERENCES talent.account ON DELETE CASCADE,
  -- A rule goes with its category, unless it was moved first.
  FOREIGN KEY (space_id, category_id) REFERENCES talent.category ON DELETE CASCADE
);
CREATE INDEX ON talent.import_rule (space_id, category_id);
CREATE INDEX ON talent.import_rule (space_id, account_id);

ALTER TABLE talent.import_rule ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
GRANT SELECT, INSERT, DELETE ON talent.import_rule TO talent_app;
GRANT UPDATE (text, sense, min_amount, max_amount, currency, account_id, payee, category_id, excluded, applied)
  ON talent.import_rule TO talent_app;
GRANT SELECT, DELETE ON talent.import_rule TO talent_policy;
GRANT UPDATE (category_id, moved_from, moved_seq) ON talent.import_rule TO talent_policy;

CREATE POLICY own ON talent.import_rule TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND owner_id = nullif(current_setting('app.user_id', true), '')::uuid AND talent.is_member())
  -- Only an account that its author reads is named: the same refusal for a hidden one and none.
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND owner_id = nullif(current_setting('app.user_id', true), '')::uuid AND talent.is_member()
    AND (account_id IS NULL OR account_id IN (SELECT talent.accounts_at(2::smallint))));

-- A category that goes into another takes the rules of every member along, seen by none.
-- One that goes without replacement takes the rules that say nothing but it.
-- +goose StatementBegin
CREATE FUNCTION talent.move_rules(p_from uuid, p_into uuid, p_seq bigint) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := nullif(current_setting('app.space_id', true), '')::uuid;
BEGIN
  IF NOT is_member() THEN
    RETURN;
  END IF;
  UPDATE import_rule SET category_id = p_into, moved_from = p_from, moved_seq = p_seq
    WHERE space_id = sid AND category_id = p_from
      AND EXISTS (SELECT FROM category WHERE space_id = sid AND id = p_into);
  -- Deleted without replacement: a rule that says something else too stays for it.
  IF p_into IS NULL THEN
    UPDATE import_rule SET category_id = NULL WHERE space_id = sid AND category_id = p_from AND (payee <> '' OR excluded);
  END IF;
END $$;
-- +goose StatementEnd

-- The rules that the merge p_seq moved go back, once its category is there again.
-- +goose StatementBegin
CREATE FUNCTION talent.return_rules(p_seq bigint) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := nullif(current_setting('app.space_id', true), '')::uuid;
BEGIN
  IF NOT is_member() THEN
    RETURN;
  END IF;
  UPDATE import_rule r SET category_id = r.moved_from, moved_from = NULL, moved_seq = NULL
    FROM merge m
    WHERE r.space_id = sid AND r.moved_seq = p_seq AND m.space_id = sid AND m.seq = p_seq
      AND m.author = current_setting('app.user_id')::uuid AND r.category_id = m.target
      AND EXISTS (SELECT FROM category WHERE space_id = sid AND id = r.moved_from);
END $$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION talent.move_rules(uuid, uuid, bigint), talent.return_rules(bigint) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.move_rules(uuid, uuid, bigint), talent.return_rules(bigint) TO talent_app;
ALTER FUNCTION talent.move_rules(uuid, uuid, bigint) OWNER TO talent_policy;
ALTER FUNCTION talent.return_rules(bigint) OWNER TO talent_policy;

-- A family that is erased takes its rules: purge_space of 00019 with one table more.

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
    UNION SELECT author FROM merge WHERE space_id = sid
    UNION SELECT author FROM schedule WHERE space_id = sid);
  -- What refers to a row goes before it.
  DELETE FROM price           WHERE space_id = sid;
  DELETE FROM trade           WHERE space_id = sid;
  DELETE FROM holding         WHERE space_id = sid;
  DELETE FROM schedule_occurrence WHERE space_id = sid;
  DELETE FROM schedule        WHERE space_id = sid;
  DELETE FROM saved_report_account WHERE space_id = sid;
  DELETE FROM saved_report    WHERE space_id = sid;
  DELETE FROM import_rule     WHERE space_id = sid;
  DELETE FROM goal            WHERE space_id = sid;
  DELETE FROM budget_amount   WHERE space_id = sid;
  DELETE FROM budget_line     WHERE space_id = sid;
  DELETE FROM budget_share    WHERE space_id = sid;
  DELETE FROM budget_account  WHERE space_id = sid;
  DELETE FROM budget          WHERE space_id = sid;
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
