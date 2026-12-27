-- +goose Up

-- Checking an account against the statement of its bank, as private/docs/design/transitions.md says.
-- While a statement is a draft its ticks are in statement_tick and lock nothing; validating it writes
-- operation.statement_id, which is what locks.

CREATE TABLE talent.statement (
  space_id    uuid        NOT NULL REFERENCES talent.space,
  id          uuid        NOT NULL,
  account_id  uuid        NOT NULL,
  currency    text        NOT NULL,
  state       text        NOT NULL CHECK (state IN ('draft', 'done')),
  from_on     date        NOT NULL CHECK (from_on BETWEEN '1900-01-01' AND '2200-12-31'),
  to_on       date        NOT NULL CHECK (to_on BETWEEN '1900-01-01' AND '2200-12-31'),
  opening     numeric     NOT NULL CHECK (abs(opening) < 1e15),
  closing     numeric     NOT NULL CHECK (abs(closing) < 1e15),
  author      uuid        NOT NULL REFERENCES talent.app_user,
  created_at  timestamptz NOT NULL DEFAULT now(),
  done_at     timestamptz,
  author_done uuid        REFERENCES talent.app_user,
  PRIMARY KEY (space_id, id),
  UNIQUE (space_id, id, account_id),
  UNIQUE (space_id, id, account_id, currency),
  -- No cascade: an account with a validated statement is not deleted.
  FOREIGN KEY (space_id, account_id, currency) REFERENCES talent.account (space_id, id, currency),
  CHECK ((state = 'done') = (done_at IS NOT NULL)),
  CHECK ((state = 'done') = (author_done IS NOT NULL))
);
CREATE UNIQUE INDEX statement_one_draft ON talent.statement (space_id, account_id) WHERE state = 'draft';
CREATE INDEX ON talent.statement (space_id, account_id, to_on);

-- What the person said of one operation in a draft; without a row, the default holds.
CREATE TABLE talent.statement_tick (
  space_id     uuid    NOT NULL,
  statement_id uuid    NOT NULL,
  account_id   uuid    NOT NULL,
  operation_id uuid    NOT NULL,
  ticked       boolean NOT NULL,
  PRIMARY KEY (space_id, statement_id, operation_id, account_id),
  FOREIGN KEY (space_id, statement_id, account_id)
    REFERENCES talent.statement (space_id, id, account_id) ON DELETE CASCADE
);

ALTER TABLE talent.operation ADD CONSTRAINT operation_statement_fkey
  FOREIGN KEY (space_id, statement_id, account_id, currency)
  REFERENCES talent.statement (space_id, id, account_id, currency)
  -- At the end, so that moving a locked operation is answered as locked and not as a broken key.
  DEFERRABLE INITIALLY DEFERRED;
CREATE INDEX ON talent.operation (space_id, statement_id);

-- The rules of the validated statements of one account, whatever changed: each balances, they follow
-- each other from the opening of the account, and hold only what belongs to them.
-- +goose StatementBegin
CREATE FUNCTION talent.check_books(sid uuid, acc uuid, code text) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  first_from date;
BEGIN
  PERFORM require_read_committed();
  PERFORM pg_advisory_xact_lock(hashtextextended(sid::text, 0));
  SELECT min(from_on) INTO first_from FROM statement WHERE space_id = sid AND account_id = acc AND state = 'done';
  IF first_from IS NULL THEN
    RETURN;
  END IF;
  IF EXISTS (
    SELECT FROM (
      SELECT s.*, lag(s.closing) OVER w AS previous, lag(s.to_on) OVER w AS previous_to
      FROM statement s WHERE s.space_id = sid AND s.account_id = acc AND s.state = 'done'
      WINDOW w AS (ORDER BY s.to_on)) s
    WHERE s.closing <> s.opening + coalesce((SELECT sum(o.amount) FROM operation o
        WHERE o.space_id = sid AND o.statement_id = s.id), 0)
      -- The first one starts from the opening of the account and what was booked before it.
      OR s.opening IS DISTINCT FROM coalesce(s.previous, (SELECT p.opening_balance + coalesce((SELECT sum(o.amount)
          FROM operation o WHERE o.space_id = sid AND o.account_id = acc AND o.state = 'posted'
            AND o.booked_on < first_from), 0)
        FROM account_private p WHERE p.space_id = sid AND p.account_id = acc))
      OR s.from_on <= s.previous_to
      OR EXISTS (SELECT FROM operation o WHERE o.space_id = sid AND o.statement_id = s.id
        AND (o.state <> 'posted' OR o.book_date > s.to_on OR o.booked_on < first_from)))
  THEN
    RAISE EXCEPTION '%', code USING ERRCODE = '23514';
  END IF;
END $$;
-- +goose StatementEnd

-- What may happen to a statement. After the row: row-level security has spoken.
-- +goose StatementBegin
CREATE FUNCTION talent.check_statement() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := coalesce(NEW.space_id, OLD.space_id);
  acc uuid := coalesce(NEW.account_id, OLD.account_id);
BEGIN
  PERFORM require_read_committed();
  PERFORM pg_advisory_xact_lock_shared(hashtextextended('account:' || acc, 0));
  IF TG_OP = 'DELETE' THEN
    IF OLD.state = 'done' THEN
      RAISE EXCEPTION 'statement_locked' USING ERRCODE = '23514';
    END IF;
    RETURN NULL;
  END IF;
  IF EXISTS (SELECT FROM account WHERE space_id = sid AND id = acc AND closed_at IS NOT NULL) THEN
    RAISE EXCEPTION 'account_closed' USING ERRCODE = '23514';
  END IF;
  IF scale(NEW.opening) > (SELECT decimals FROM currency WHERE code = NEW.currency)
     OR scale(NEW.closing) > (SELECT decimals FROM currency WHERE code = NEW.currency) THEN
    RAISE EXCEPTION 'amount_scale' USING ERRCODE = '23514';
  END IF;
  IF TG_OP = 'INSERT' THEN
    IF NEW.state <> 'draft' THEN
      RAISE EXCEPTION 'statement_locked' USING ERRCODE = '23514';
    END IF;
  ELSIF OLD.state = 'done' THEN
    -- Unlocking and nothing else: by a holder, the latest first.
    IF NEW.state <> 'draft'
       OR (NEW.opening, NEW.closing, NEW.from_on) IS DISTINCT FROM (OLD.opening, OLD.closing, OLD.from_on)
       OR acc NOT IN (SELECT accounts_at(4::smallint)) THEN
      RAISE EXCEPTION 'statement_locked' USING ERRCODE = '23514';
    END IF;
    IF EXISTS (SELECT FROM statement WHERE space_id = sid AND account_id = acc AND state = 'done'
               AND to_on > OLD.to_on) THEN
      RAISE EXCEPTION 'statement_not_last' USING ERRCODE = '23514';
    END IF;
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- An operation joins or leaves a statement only while it is a draft, so that a validated one keeps
-- exactly what it was validated with. And nothing new is booked inside the validated period: an
-- operation whose booking date is not known yet is accepted, and waits for the next statement.
-- +goose StatementBegin
CREATE FUNCTION talent.check_period() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  old_statement uuid;
  joins boolean;
BEGIN
  PERFORM require_read_committed();
  IF TG_OP = 'UPDATE' THEN
    old_statement := OLD.statement_id;
  END IF;
  IF NEW.statement_id IS DISTINCT FROM old_statement AND EXISTS (SELECT FROM statement
     WHERE space_id = NEW.space_id AND id IN (old_statement, NEW.statement_id) AND state = 'done') THEN
    RAISE EXCEPTION 'operation_locked' USING ERRCODE = '23514';
  END IF;
  joins := TG_OP = 'INSERT';
  IF TG_OP = 'UPDATE' THEN
    joins := (NEW.booked_on, NEW.account_id, NEW.state) IS DISTINCT FROM (OLD.booked_on, OLD.account_id, OLD.state);
  END IF;
  IF joins AND NEW.statement_id IS NULL AND NEW.state = 'posted' AND EXISTS (SELECT FROM statement
     WHERE space_id = NEW.space_id AND account_id = NEW.account_id AND state = 'done'
     HAVING NEW.booked_on BETWEEN min(from_on) AND max(to_on)) THEN
    RAISE EXCEPTION 'period_locked' USING ERRCODE = '23514';
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- The opening of an account only moves back once a statement is validated (the sums are checked at
-- the end of the transaction).
-- +goose StatementBegin
CREATE FUNCTION talent.check_opening() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
BEGIN
  IF EXISTS (SELECT FROM statement WHERE space_id = NEW.space_id AND account_id = NEW.account_id AND state = 'done'
             HAVING NEW.opening_date > min(from_on)) THEN
    RAISE EXCEPTION 'opening_locked' USING ERRCODE = '23514';
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- At the end of the transaction, for every way the books could stop agreeing with a statement.
-- +goose StatementBegin
CREATE FUNCTION talent.check_statement_books() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  r record;
BEGIN
  IF TG_TABLE_NAME = 'statement' THEN
    -- A draft holds no operation: it would be locked with no way to unlock it.
    IF EXISTS (SELECT FROM operation o JOIN statement s ON (s.space_id, s.id) = (o.space_id, o.statement_id)
               WHERE s.space_id = NEW.space_id AND s.id = NEW.id AND s.state = 'draft') THEN
      RAISE EXCEPTION 'statement_locked' USING ERRCODE = '23514';
    END IF;
    PERFORM check_books(NEW.space_id, NEW.account_id, 'statement_gap');
  ELSIF TG_TABLE_NAME = 'account_private' THEN
    PERFORM check_books(NEW.space_id, NEW.account_id, 'opening_locked');
  ELSE
    IF TG_OP <> 'DELETE' AND EXISTS (SELECT FROM operation o JOIN statement s ON (s.space_id, s.id) = (o.space_id, o.statement_id)
       WHERE o.space_id = NEW.space_id AND o.id = NEW.id AND s.state = 'draft') THEN
      RAISE EXCEPTION 'statement_locked' USING ERRCODE = '23514';
    END IF;
    -- A locked operation is already held by the row checks: only what was booked before the first
    -- statement can still move its opening.
    FOR r IN
      SELECT a.acc, a.sid FROM (VALUES
        (CASE WHEN TG_OP <> 'INSERT' THEN OLD.account_id END, CASE WHEN TG_OP <> 'INSERT' THEN OLD.space_id END,
         CASE WHEN TG_OP <> 'INSERT' THEN OLD.booked_on END),
        (CASE WHEN TG_OP <> 'DELETE' THEN NEW.account_id END, CASE WHEN TG_OP <> 'DELETE' THEN NEW.space_id END,
         CASE WHEN TG_OP <> 'DELETE' THEN NEW.booked_on END)) a(acc, sid, booked)
      WHERE EXISTS (SELECT FROM statement s WHERE s.space_id = a.sid AND s.account_id = a.acc AND s.state = 'done'
        HAVING a.booked < min(s.from_on))
    LOOP
      PERFORM check_books(r.sid, r.acc, 'period_locked');
    END LOOP;
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER rules AFTER INSERT OR UPDATE OR DELETE ON talent.statement
  FOR EACH ROW EXECUTE FUNCTION talent.check_statement();
CREATE TRIGGER period AFTER INSERT OR UPDATE ON talent.operation
  FOR EACH ROW EXECUTE FUNCTION talent.check_period();
CREATE TRIGGER period AFTER UPDATE OF opening_balance, opening_date ON talent.account_private
  FOR EACH ROW EXECUTE FUNCTION talent.check_opening();
CREATE CONSTRAINT TRIGGER proven AFTER INSERT OR UPDATE ON talent.statement
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION talent.check_statement_books();
CREATE CONSTRAINT TRIGGER proven AFTER INSERT OR UPDATE OR DELETE ON talent.operation
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION talent.check_statement_books();
CREATE CONSTRAINT TRIGGER proven AFTER UPDATE OF opening_balance, opening_date ON talent.account_private
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION talent.check_statement_books();

REVOKE ALL ON FUNCTION talent.check_books(uuid, uuid, text), talent.check_statement(), talent.check_period(),
  talent.check_opening(), talent.check_statement_books() FROM PUBLIC;
ALTER FUNCTION talent.check_books(uuid, uuid, text) OWNER TO talent_policy;
ALTER FUNCTION talent.check_statement() OWNER TO talent_policy;
ALTER FUNCTION talent.check_period() OWNER TO talent_policy;
ALTER FUNCTION talent.check_opening() OWNER TO talent_policy;
ALTER FUNCTION talent.check_statement_books() OWNER TO talent_policy;
GRANT SELECT ON talent.statement TO talent_policy;

GRANT SELECT, DELETE ON talent.statement TO talent_app;
GRANT INSERT (space_id, id, account_id, currency, state, from_on, to_on, opening, closing, author)
  ON talent.statement TO talent_app;
GRANT UPDATE (state, from_on, opening, closing, done_at, author_done) ON talent.statement TO talent_app;
GRANT SELECT, INSERT ON talent.statement_tick TO talent_app;
GRANT UPDATE (ticked) ON talent.statement_tick TO talent_app;
GRANT UPDATE (statement_id) ON talent.operation TO talent_app;

ALTER TABLE talent.statement      ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.statement_tick ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;

CREATE POLICY read ON talent.statement FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint)));
CREATE POLICY edit ON talent.statement TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));
CREATE POLICY own_name ON talent.statement AS RESTRICTIVE FOR INSERT TO talent_app
  WITH CHECK (author = nullif(current_setting('app.user_id', true), '')::uuid);

CREATE POLICY read ON talent.statement_tick FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint)));
-- The operation is one of the account that the caller sees: a tick tells nothing of any other.
CREATE POLICY edit ON talent.statement_tick TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)))
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint))
    AND EXISTS (SELECT FROM talent.operation o WHERE o.space_id = statement_tick.space_id
      AND o.id = statement_tick.operation_id AND o.account_id = statement_tick.account_id));
