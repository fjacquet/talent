-- +goose Up

-- Repeating operations (design/echeances-budgets.md) and the personal minimum of an account (CPT-4).
-- A near occurrence is an ordinary planned operation; schedule_occurrence says which day of which
-- series it is, and stays when the operation is deleted, so that the day is never written again.

CREATE TABLE talent.schedule (
  space_id      uuid     NOT NULL REFERENCES talent.space,
  id            uuid     NOT NULL,
  account_id    uuid     NOT NULL,
  -- Set for a series of transfers: seen by who reads both accounts alone.
  to_account_id uuid,
  -- Who the daily task writes as; every change of the series makes its maker the author.
  author        uuid     NOT NULL REFERENCES talent.app_user,
  template      jsonb    NOT NULL,
  every_n       integer  NOT NULL CHECK (every_n BETWEEN 1 AND 1000),
  unit          text     NOT NULL CHECK (unit IN ('day', 'week', 'month', 'year')),
  starts_on     date     NOT NULL CHECK (starts_on BETWEEN '1900-01-01' AND '2200-12-31'),
  ends_on       date     CHECK (ends_on BETWEEN '1899-12-31' AND '2200-12-31'),
  times         integer  CHECK (times BETWEEN 1 AND 1000),
  -- How far the amount of a bank line may be from that of an occurrence, in the currency of account_id.
  tolerance     numeric  NOT NULL DEFAULT 0 CHECK (tolerance >= 0 AND tolerance < 1e15),
  auto_confirm  boolean  NOT NULL DEFAULT false,
  remind_days   smallint NOT NULL DEFAULT 0 CHECK (remind_days BETWEEN 0 AND 14),
  -- No day before these is written, or confirmed by itself.
  write_from    date     NOT NULL,
  auto_from     date     NOT NULL,
  -- The day its step last changed: what was written before stands for its own day alone.
  step_from     date,
  -- Its author lost the right to write it: « à reprendre ».
  stopped_at    timestamptz,
  version       integer  NOT NULL DEFAULT 1,
  PRIMARY KEY (space_id, id),
  FOREIGN KEY (space_id, account_id) REFERENCES talent.account ON DELETE CASCADE,
  FOREIGN KEY (space_id, to_account_id) REFERENCES talent.account ON DELETE CASCADE,
  CHECK (account_id <> to_account_id)
);
CREATE INDEX ON talent.schedule (space_id, account_id);
CREATE INDEX ON talent.schedule (space_id, to_account_id);

-- One row per day and side that the series wrote. No key to the operation: one deleted and brought
-- back by an undo is the same occurrence.
CREATE TABLE talent.schedule_occurrence (
  space_id     uuid NOT NULL,
  schedule_id  uuid NOT NULL,
  day          date NOT NULL,
  -- The account of the series it was written on. In the key: a day is never written twice.
  account_id   uuid NOT NULL,
  operation_id uuid NOT NULL,
  PRIMARY KEY (space_id, schedule_id, day, account_id),
  FOREIGN KEY (space_id, schedule_id) REFERENCES talent.schedule ON DELETE CASCADE,
  FOREIGN KEY (space_id, account_id) REFERENCES talent.account ON DELETE CASCADE
);
CREATE INDEX ON talent.schedule_occurrence (space_id, operation_id);

-- The minimum of one person for one account, in the currency it was given in.
ALTER TABLE talent.account_view
  ADD COLUMN minimum numeric CHECK (abs(minimum) < 1e15),
  ADD COLUMN minimum_currency text REFERENCES talent.currency,
  ADD CHECK ((minimum IS NULL) = (minimum_currency IS NULL));
GRANT UPDATE (minimum, minimum_currency) ON talent.account_view TO talent_app;

GRANT SELECT, INSERT, DELETE ON talent.schedule, talent.schedule_occurrence TO talent_app;
GRANT UPDATE (author, template, every_n, unit, starts_on, ends_on, times, tolerance, auto_confirm, remind_days,
  write_from, auto_from, step_from, stopped_at, version) ON talent.schedule TO talent_app;

ALTER TABLE talent.schedule ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.schedule_occurrence ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;

CREATE POLICY read ON talent.schedule FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint))
    AND (to_account_id IS NULL OR to_account_id IN (SELECT talent.accounts_at(2::smallint))));
CREATE POLICY add ON talent.schedule FOR INSERT TO talent_app
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND author = nullif(current_setting('app.user_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint))
    AND (to_account_id IS NULL OR to_account_id IN (SELECT talent.accounts_at(3::smallint))));
CREATE POLICY change ON talent.schedule FOR UPDATE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint))
    AND (to_account_id IS NULL OR to_account_id IN (SELECT talent.accounts_at(3::smallint))))
  WITH CHECK (author = nullif(current_setting('app.user_id', true), '')::uuid);
CREATE POLICY remove ON talent.schedule FOR DELETE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint))
    AND (to_account_id IS NULL OR to_account_id IN (SELECT talent.accounts_at(3::smallint))));

-- A mark follows its series, which its own policies hide.
CREATE POLICY read ON talent.schedule_occurrence FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND EXISTS (SELECT FROM talent.schedule s
      WHERE s.space_id = schedule_occurrence.space_id AND s.id = schedule_occurrence.schedule_id));
CREATE POLICY add ON talent.schedule_occurrence FOR INSERT TO talent_app
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND EXISTS (SELECT FROM talent.schedule s
      WHERE s.space_id = schedule_occurrence.space_id AND s.id = schedule_occurrence.schedule_id
        AND schedule_occurrence.account_id IN (s.account_id, s.to_account_id)
        AND s.account_id IN (SELECT talent.accounts_at(3::smallint))
        AND (s.to_account_id IS NULL OR s.to_account_id IN (SELECT talent.accounts_at(3::smallint)))));
CREATE POLICY remove ON talent.schedule_occurrence FOR DELETE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND EXISTS (SELECT FROM talent.schedule s
      WHERE s.space_id = schedule_occurrence.space_id AND s.id = schedule_occurrence.schedule_id
        AND s.account_id IN (SELECT talent.accounts_at(3::smallint))
        AND (s.to_account_id IS NULL OR s.to_account_id IN (SELECT talent.accounts_at(3::smallint)))));

-- A series stops as soon as its author may no longer write it, whatever took the right: a change of
-- access, a removal from the family, the closing of an account or another currency for it.
-- +goose StatementBegin
CREATE FUNCTION talent.stop_schedules() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
BEGIN
  IF TG_TABLE_NAME = 'account' THEN
    UPDATE schedule SET stopped_at = now() WHERE space_id = NEW.space_id AND stopped_at IS NULL
      AND (account_id = NEW.id OR to_account_id = NEW.id);
  ELSIF TG_OP = 'DELETE' OR NEW.level < 3 THEN
    UPDATE schedule SET stopped_at = now() WHERE space_id = OLD.space_id AND stopped_at IS NULL
      AND author = OLD.user_id AND (account_id = OLD.account_id OR to_account_id = OLD.account_id);
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER stop_schedules AFTER UPDATE OR DELETE ON talent.account_access
  FOR EACH ROW EXECUTE FUNCTION talent.stop_schedules();
CREATE TRIGGER stop_schedules AFTER UPDATE OF closed_at ON talent.account
  FOR EACH ROW WHEN (NEW.closed_at IS NOT NULL) EXECUTE FUNCTION talent.stop_schedules();
-- A series says its amounts in the currency of its account, which may change while nothing is written.
CREATE TRIGGER stop_schedules_currency AFTER UPDATE OF currency ON talent.account
  FOR EACH ROW WHEN (NEW.currency IS DISTINCT FROM OLD.currency) EXECUTE FUNCTION talent.stop_schedules();

-- A series keeps the category it was given, and what is written follows what became of it: the target
-- of a merge, chains of merges included. A merge taken back brings the category back, and nothing else
-- is needed. Null when nothing is left of it.
-- +goose StatementBegin
CREATE FUNCTION talent.follow_category(p_id uuid) RETURNS uuid
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := nullif(current_setting('app.space_id', true), '')::uuid;
  c uuid := p_id;
BEGIN
  IF NOT is_member() THEN
    RETURN NULL;
  END IF;
  -- Bounded: merges taken back and made the other way round could lead in a circle.
  FOR step IN 1 .. 100 LOOP
    IF c IS NULL OR EXISTS (SELECT FROM category WHERE space_id = sid AND id = c) THEN
      RETURN c;
    END IF;
    SELECT m.target INTO c FROM merge m WHERE m.space_id = sid AND m.kind = 'category' AND m.source = c
      -- One taken back leads nowhere.
      AND NOT EXISTS (SELECT FROM change_log u WHERE u.space_id = sid AND u.undoes = m.seq AND u.author = m.author)
      ORDER BY m.seq DESC LIMIT 1;
  END LOOP;
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- A deletion with a replacement is written nowhere that could be followed: the series take it here,
-- before delete_category, those out of the caller's sight included, as that function does the lines.
-- +goose StatementBegin
CREATE FUNCTION talent.replace_schedule_category(p_from uuid, p_to uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := nullif(current_setting('app.space_id', true), '')::uuid;
  old uuid;
BEGIN
  IF NOT is_member() THEN
    RAISE EXCEPTION 'not_found' USING ERRCODE = '42501';
  END IF;
  FOR old IN
    SELECT v FROM (
      SELECT (l ->> 'category_id')::uuid AS v FROM schedule s, jsonb_array_elements(coalesce(s.template -> 'splits', '[]')) l
        WHERE s.space_id = sid
      UNION SELECT (s.template ->> 'fee_category_id')::uuid FROM schedule s WHERE s.space_id = sid) x
    WHERE v IS NOT NULL AND follow_category(v) = p_from
  LOOP
    UPDATE schedule SET template = replace(template::text, '"' || old || '"', coalesce('"' || p_to || '"', 'null'))::jsonb
      WHERE space_id = sid AND strpos(template::text, old::text) > 0;
  END LOOP;
END $$;
-- +goose StatementEnd

-- The history of a series is on its account, and follows the rights on it (droits.md). One of transfers
-- names a second account, which has to be read too.
CREATE POLICY series ON talent.change_log AS RESTRICTIVE FOR SELECT TO talent_app
  USING (object <> 'schedule'
    OR coalesce(after ->> 'to_account_id', before ->> 'to_account_id') IS NULL
    OR coalesce(after ->> 'to_account_id', before ->> 'to_account_id')::uuid IN (SELECT talent.accounts_at(2::smallint)));

-- The payee a series names on an account that others read becomes common, as that of an operation
-- does: they see the name in the series, and what they write of it must be the same payee.
-- +goose StatementBegin
CREATE FUNCTION talent.share_series_payees() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
BEGIN
  PERFORM require_read_committed();
  -- The lock of share_payees: of a series and a new reader written at once, the second sees the first.
  PERFORM pg_advisory_xact_lock(hashtextextended(NEW.space_id::text, 0));
  UPDATE payee p SET shared = true
  FROM schedule s
  JOIN account_access a ON a.space_id = s.space_id AND a.account_id = s.account_id
  -- Who left may keep a right on a closed account, and reads nothing.
  JOIN membership m ON m.space_id = a.space_id AND m.user_id = a.user_id
  JOIN payee named ON named.space_id = s.space_id AND named.id = (s.template ->> 'payee_id')::uuid
  WHERE p.space_id = NEW.space_id AND NOT p.shared AND s.space_id = p.space_id AND s.account_id = NEW.account_id
    -- The name that the series holds and, after a merge, the one it leads to: both are needed to follow it.
    AND p.id IN (named.id, named.merged_into) AND a.user_id <> p.owner_id AND a.level >= 2;
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE CONSTRAINT TRIGGER share_series AFTER INSERT OR UPDATE ON talent.schedule
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION talent.share_series_payees();
CREATE CONSTRAINT TRIGGER share_series_on_access AFTER INSERT OR UPDATE ON talent.account_access
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.level >= 2)
  EXECUTE FUNCTION talent.share_series_payees();
REVOKE ALL ON FUNCTION talent.share_series_payees() FROM PUBLIC;
ALTER FUNCTION talent.share_series_payees() OWNER TO talent_policy;

-- What the daily task has to go through, in every family: ids alone, for the auth pool.
CREATE FUNCTION talent.schedules_to_run() RETURNS TABLE (space_id uuid, schedule_id uuid, author uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  SELECT s.space_id, s.id, s.author FROM schedule s JOIN space f ON f.id = s.space_id
  WHERE s.stopped_at IS NULL AND f.deleted_at IS NULL AND NOT f.restoring
  ORDER BY s.space_id, s.id
$$;

REVOKE ALL ON FUNCTION talent.stop_schedules(), talent.follow_category(uuid),
  talent.replace_schedule_category(uuid, uuid), talent.schedules_to_run() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.follow_category(uuid), talent.replace_schedule_category(uuid, uuid) TO talent_app;
GRANT EXECUTE ON FUNCTION talent.schedules_to_run() TO talent_auth;
ALTER FUNCTION talent.stop_schedules() OWNER TO talent_policy;
ALTER FUNCTION talent.follow_category(uuid) OWNER TO talent_policy;
ALTER FUNCTION talent.replace_schedule_category(uuid, uuid) OWNER TO talent_policy;
ALTER FUNCTION talent.schedules_to_run() OWNER TO talent_policy;
GRANT SELECT, DELETE ON talent.schedule, talent.schedule_occurrence TO talent_policy;
GRANT UPDATE (stopped_at, template) ON talent.schedule TO talent_policy;

-- Erasing a family takes its series too: purge_space of 00014 with two tables and their authors.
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
  DELETE FROM schedule_occurrence WHERE space_id = sid;
  DELETE FROM schedule        WHERE space_id = sid;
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
