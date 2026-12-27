-- +goose Up

-- Saved reports (RAP-5): how the reports screen was set, private to its author. Nothing of the figures.
CREATE TABLE talent.saved_report (
  space_id uuid NOT NULL REFERENCES talent.space,
  id       uuid NOT NULL,
  owner_id uuid NOT NULL,
  name     text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
  period   text NOT NULL CHECK (period IN ('month', 'quarter', 'year', 'free')),
  -- A relative period: 0 is the one under way, 1 the one before. A fixed one has its first day instead,
  -- and a free one its last day too.
  back     smallint CHECK (back IN (0, 1)),
  from_on  date CHECK (from_on BETWEEN '1900-01-01' AND '2200-12-31'),
  to_on    date CHECK (to_on BETWEEN from_on AND '2200-12-31'),
  side     text NOT NULL CHECK (side IN ('spent', 'received')),
  grouping text NOT NULL CHECK (grouping IN ('category', 'payee', 'account')),
  compare  text NOT NULL CHECK (compare IN ('', 'previous', 'year')),
  -- Chosen accounts, those of saved_report_account; else all that are read, those of later included.
  chosen   boolean NOT NULL,
  PRIMARY KEY (space_id, id),
  CHECK ((back IS NULL) = (from_on IS NOT NULL)),
  CHECK ((period = 'free') = (to_on IS NOT NULL)),
  CHECK (period <> 'free' OR back IS NULL),
  -- A member who leaves takes their reports with them.
  FOREIGN KEY (space_id, owner_id) REFERENCES talent.membership ON DELETE CASCADE
);

CREATE TABLE talent.saved_report_account (
  space_id   uuid NOT NULL,
  report_id  uuid NOT NULL,
  account_id uuid NOT NULL,
  PRIMARY KEY (space_id, report_id, account_id),
  FOREIGN KEY (space_id, report_id) REFERENCES talent.saved_report ON DELETE CASCADE,
  FOREIGN KEY (space_id, account_id) REFERENCES talent.account ON DELETE CASCADE
);
CREATE INDEX ON talent.saved_report_account (space_id, account_id);

ALTER TABLE talent.saved_report         ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.saved_report_account ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;

GRANT SELECT, INSERT, DELETE ON talent.saved_report, talent.saved_report_account TO talent_app;
GRANT UPDATE (name) ON talent.saved_report TO talent_app;
GRANT SELECT, DELETE ON talent.saved_report, talent.saved_report_account TO talent_policy;

CREATE POLICY own ON talent.saved_report TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND owner_id = nullif(current_setting('app.user_id', true), '')::uuid AND talent.is_member());

-- An account is seen in a report, and put there, only while its author reads it.
CREATE POLICY own ON talent.saved_report_account TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint))
    AND EXISTS (SELECT FROM talent.saved_report r WHERE r.space_id = saved_report_account.space_id AND r.id = report_id));

-- A family that is erased takes its saved reports: purge_space of 00017 with two tables more.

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
