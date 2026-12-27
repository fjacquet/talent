-- +goose Up

-- Bank imports, as private/docs/design/allocations.md says. A preview belongs to its author alone.
-- A bank line is proof and never changes; an allocation ties a part of it to an operation.

CREATE TABLE talent.import (
  space_id   uuid        NOT NULL REFERENCES talent.space,
  id         uuid        NOT NULL,
  author     uuid        NOT NULL REFERENCES talent.app_user,
  state      text        NOT NULL CHECK (state IN ('preview', 'done', 'undone')),
  format     text        NOT NULL CHECK (char_length(format) BETWEEN 1 AND 40),
  file_name  text        NOT NULL CHECK (char_length(file_name) BETWEEN 1 AND 255),
  file_hash  text        NOT NULL CHECK (file_hash ~ '^[0-9a-f]{64}$'),
  mapping    jsonb,
  -- The number of its action, once done.
  seq        bigint,
  created_at timestamptz NOT NULL DEFAULT now(),
  done_at    timestamptz,
  PRIMARY KEY (space_id, id),
  CHECK ((state = 'preview') = (seq IS NULL)),
  CHECK ((state = 'preview') = (done_at IS NULL))
);
CREATE UNIQUE INDEX import_one_preview ON talent.import (space_id, author) WHERE state = 'preview';

-- A preview holds no account back: a refusal would tell that someone has one.
CREATE TABLE talent.import_row (
  space_id   uuid    NOT NULL,
  import_id  uuid    NOT NULL,
  position   integer NOT NULL,
  account_id uuid,
  data       jsonb   NOT NULL,
  decision   text    NOT NULL CHECK (decision IN ('new', 'link', 'known', 'check', 'rejected', 'ignored')),
  reason     text    NOT NULL,
  targets    uuid[]  NOT NULL DEFAULT '{}',
  choice     jsonb,
  PRIMARY KEY (space_id, import_id, position),
  FOREIGN KEY (space_id, import_id) REFERENCES talent.import ON DELETE CASCADE,
  FOREIGN KEY (space_id, account_id) REFERENCES talent.account ON DELETE SET NULL (account_id)
);

CREATE TABLE talent.import_account (
  space_id   uuid NOT NULL,
  import_id  uuid NOT NULL,
  -- The account as the file names it.
  key        text NOT NULL,
  account_id uuid,
  currency   text NOT NULL REFERENCES talent.currency,
  opening    numeric,
  closing    numeric,
  from_on    date CHECK (from_on BETWEEN '1900-01-01' AND '2200-12-31'),
  to_on      date CHECK (to_on BETWEEN '1900-01-01' AND '2200-12-31'),
  PRIMARY KEY (space_id, import_id, key, currency),
  FOREIGN KEY (space_id, import_id) REFERENCES talent.import ON DELETE CASCADE,
  FOREIGN KEY (space_id, account_id) REFERENCES talent.account ON DELETE SET NULL (account_id)
);

CREATE TABLE talent.bank_line (
  space_id          uuid    NOT NULL,
  id                uuid    NOT NULL,
  account_id        uuid    NOT NULL,
  import_id         uuid    NOT NULL,
  currency          text    NOT NULL,
  amount            numeric NOT NULL,
  operated_on       date    CHECK (operated_on BETWEEN '1900-01-01' AND '2200-12-31'),
  booked_on         date    CHECK (booked_on BETWEEN '1900-01-01' AND '2200-12-31'),
  value_on          date    CHECK (value_on BETWEEN '1900-01-01' AND '2200-12-31'),
  -- The time the file gives, with no zone: it pairs the two halves of an exchange made at one second.
  at                timestamp CHECK (at >= '1900-01-01' AND at < '2201-01-01'),
  text              text    NOT NULL,
  payee             text,
  original_amount   numeric,
  original_currency text    REFERENCES talent.currency,
  printed_rate      numeric CHECK (printed_rate > 0 AND printed_rate < 1e15),
  balance           numeric,
  fingerprint       text    NOT NULL CHECK (fingerprint ~ '^(ref|row):1:.'),
  PRIMARY KEY (space_id, id),
  UNIQUE (space_id, id, account_id, currency),
  UNIQUE (space_id, account_id, fingerprint),
  FOREIGN KEY (space_id, account_id, currency) REFERENCES talent.account (space_id, id, currency),
  FOREIGN KEY (space_id, import_id) REFERENCES talent.import,
  CHECK (coalesce(operated_on, booked_on, value_on) IS NOT NULL),
  CHECK ((original_amount IS NULL) = (original_currency IS NULL))
);
CREATE INDEX ON talent.bank_line (space_id, import_id);

CREATE TABLE talent.allocation (
  space_id     uuid        NOT NULL,
  line_id      uuid        NOT NULL,
  operation_id uuid        NOT NULL,
  account_id   uuid        NOT NULL,
  currency     text        NOT NULL,
  amount       numeric     NOT NULL CHECK (amount <> 0),
  method       text        NOT NULL CHECK (method IN ('import', 'manual')),
  author       uuid        NOT NULL REFERENCES talent.app_user,
  -- Not granted: the database dates a link, and knows by it those of the current transaction.
  at           timestamptz NOT NULL DEFAULT now(),
  -- account_id is in the key so that a guess about a hidden pair fails as any other: a unique index
  -- answers before the foreign keys do. A line has one account, so the pair stays unique.
  PRIMARY KEY (space_id, line_id, operation_id, account_id),
  FOREIGN KEY (space_id, line_id, account_id, currency)
    REFERENCES talent.bank_line (space_id, id, account_id, currency),
  FOREIGN KEY (space_id, operation_id, account_id, currency)
    REFERENCES talent.operation (space_id, id, account_id, currency)
);
CREATE INDEX ON talent.allocation (space_id, operation_id);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION talent.check_amount() RETURNS trigger
LANGUAGE plpgsql SET search_path = talent, pg_temp AS $$
DECLARE
  amounts numeric[];
  codes   text[];
BEGIN
  IF TG_TABLE_NAME = 'operation' THEN
    amounts := ARRAY[NEW.amount, NEW.original_amount];
    codes := ARRAY[NEW.currency, NEW.original_currency];
  ELSIF TG_TABLE_NAME IN ('split', 'allocation') THEN
    amounts := ARRAY[NEW.amount];
    codes := ARRAY[NEW.currency];
  ELSIF TG_TABLE_NAME = 'bank_line' THEN
    amounts := ARRAY[NEW.amount, NEW.original_amount, NEW.balance];
    codes := ARRAY[NEW.currency, NEW.original_currency, NEW.currency];
  ELSIF TG_TABLE_NAME = 'import_account' THEN
    amounts := ARRAY[NEW.opening, NEW.closing];
    codes := ARRAY[NEW.currency, NEW.currency];
  ELSIF TG_TABLE_NAME = 'account_private' THEN
    amounts := ARRAY[NEW.opening_balance];
    codes := ARRAY[(SELECT currency FROM account WHERE space_id = NEW.space_id AND id = NEW.account_id)];
  ELSE -- account: its opening balance must still fit the new currency.
    amounts := ARRAY[(SELECT opening_balance FROM account_private WHERE space_id = NEW.space_id AND account_id = NEW.id)];
    codes := ARRAY[NEW.currency];
  END IF;
  FOR i IN 1 .. cardinality(amounts) LOOP
    CONTINUE WHEN amounts[i] IS NULL;
    -- The limit of internal/money. NaN and Infinity compare above any number.
    IF NOT abs(amounts[i]) < 1e15 THEN
      RAISE EXCEPTION 'amount_range' USING ERRCODE = '22003';
    END IF;
    IF scale(amounts[i]) > (SELECT decimals FROM currency WHERE code = codes[i]) THEN
      RAISE EXCEPTION 'amount_scale' USING ERRCODE = '23514';
    END IF;
  END LOOP;
  RETURN NEW;
END $$;
-- +goose StatementEnd

-- A line names an import of its author. Before the foreign key, so that the import of someone else
-- and one that does not exist get the same answer.
-- +goose StatementBegin
CREATE FUNCTION talent.check_own_import() RETURNS trigger
LANGUAGE plpgsql SET search_path = talent, pg_temp AS $$
BEGIN
  IF NOT EXISTS (SELECT FROM import WHERE space_id = NEW.space_id AND id = NEW.import_id) THEN
    RAISE EXCEPTION 'not_found' USING ERRCODE = '23503';
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd

-- A closed account takes no line and no link, and gives none back; a locked operation keeps its links.
-- After the row, as check_locked: row-level security has spoken.
-- +goose StatementBegin
CREATE FUNCTION talent.check_bank_locked() RETURNS trigger
LANGUAGE plpgsql SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := coalesce(NEW.space_id, OLD.space_id);
  acc uuid := coalesce(NEW.account_id, OLD.account_id);
BEGIN
  PERFORM require_read_committed();
  PERFORM pg_advisory_xact_lock_shared(hashtextextended('account:' || acc, 0));
  IF EXISTS (SELECT FROM account WHERE space_id = sid AND id = acc AND closed_at IS NOT NULL) THEN
    RAISE EXCEPTION 'account_closed' USING ERRCODE = '23514';
  END IF;
  IF TG_TABLE_NAME = 'allocation' THEN
    IF EXISTS (SELECT FROM operation WHERE space_id = sid
               AND id = coalesce(NEW.operation_id, OLD.operation_id) AND statement_id IS NOT NULL) THEN
      RAISE EXCEPTION 'operation_locked' USING ERRCODE = '23514';
    END IF;
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- While a link stands, its operation stays posted, with its amount, on its account. Detach first.
-- +goose StatementBegin
CREATE FUNCTION talent.check_linked() RETURNS trigger
LANGUAGE plpgsql SET search_path = talent, pg_temp AS $$
BEGIN
  IF (TG_OP = 'DELETE'
      OR (NEW.amount, NEW.currency, NEW.account_id) IS DISTINCT FROM (OLD.amount, OLD.currency, OLD.account_id)
      OR (NEW.state IS DISTINCT FROM OLD.state AND NEW.state <> 'posted'))
     AND EXISTS (SELECT FROM allocation WHERE space_id = OLD.space_id AND operation_id = OLD.id) THEN
    RAISE EXCEPTION 'operation_linked' USING ERRCODE = '23514';
  END IF;
  IF TG_OP = 'DELETE' THEN
    RETURN OLD;
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd

-- The sums, at the end of the transaction, under the lock of check_operation. It runs again for a
-- changed operation: a link made meanwhile by another transaction shows only here.
-- +goose StatementBegin
CREATE FUNCTION talent.check_allocation() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := coalesce(NEW.space_id, OLD.space_id);
  oid uuid;
  r record;
BEGIN
  PERFORM require_read_committed();
  PERFORM pg_advisory_xact_lock(hashtextextended(sid::text, 0));
  IF TG_TABLE_NAME = 'operation' THEN
    oid := NEW.id;
  ELSE
    oid := coalesce(NEW.operation_id, OLD.operation_id);
    -- What is left of a line never takes the other sign.
    IF EXISTS (SELECT FROM bank_line l
               WHERE l.space_id = sid AND l.id = coalesce(NEW.line_id, OLD.line_id)
                 AND sign(l.amount - coalesce((SELECT sum(a.amount) FROM allocation a
                       WHERE a.space_id = sid AND a.line_id = l.id), 0)) NOT IN (0, sign(l.amount))) THEN
      RAISE EXCEPTION 'allocation_sum' USING ERRCODE = '23514';
    END IF;
  END IF;

  SELECT o.state, o.amount, sum(a.amount) AS total, bool_or(sign(a.amount) <> sign(o.amount)) AS crossed,
         bool_or(a.at = now()) AS linked_now INTO r
  FROM operation o JOIN allocation a ON (a.space_id, a.operation_id) = (o.space_id, o.id)
  WHERE o.space_id = sid AND o.id = oid
  GROUP BY o.space_id, o.id;
  IF NOT FOUND THEN
    RETURN NULL;
  END IF;
  IF r.state <> 'posted' THEN
    RAISE EXCEPTION 'operation_linked' USING ERRCODE = '23514';
  END IF;
  IF r.crossed OR abs(r.total) > abs(r.amount) THEN
    RAISE EXCEPTION 'allocation_sum' USING ERRCODE = '23514';
  END IF;
  -- Fully linked, its bank dates move only with a link.
  IF TG_TABLE_NAME = 'operation' AND NOT r.linked_now THEN
    IF (NEW.amount, NEW.account_id) IS DISTINCT FROM (OLD.amount, OLD.account_id)
       OR (r.total = r.amount AND (NEW.booked_on, NEW.value_on) IS DISTINCT FROM (OLD.booked_on, OLD.value_on)) THEN
      RAISE EXCEPTION 'operation_linked' USING ERRCODE = '23514';
    END IF;
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER amount BEFORE INSERT OR UPDATE ON talent.import_account
  FOR EACH ROW EXECUTE FUNCTION talent.check_amount();
CREATE TRIGGER amount BEFORE INSERT ON talent.bank_line
  FOR EACH ROW EXECUTE FUNCTION talent.check_amount();
CREATE TRIGGER amount BEFORE INSERT ON talent.allocation
  FOR EACH ROW EXECUTE FUNCTION talent.check_amount();
CREATE TRIGGER own_import BEFORE INSERT ON talent.bank_line
  FOR EACH ROW EXECUTE FUNCTION talent.check_own_import();
CREATE TRIGGER locked AFTER INSERT OR DELETE ON talent.bank_line
  FOR EACH ROW EXECUTE FUNCTION talent.check_bank_locked();
CREATE TRIGGER locked AFTER INSERT OR DELETE ON talent.allocation
  FOR EACH ROW EXECUTE FUNCTION talent.check_bank_locked();
-- Before the row, so that it answers before the foreign key of the allocations.
CREATE TRIGGER linked BEFORE UPDATE OR DELETE ON talent.operation
  FOR EACH ROW EXECUTE FUNCTION talent.check_linked();
CREATE CONSTRAINT TRIGGER allocated AFTER INSERT OR DELETE ON talent.allocation
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION talent.check_allocation();
CREATE CONSTRAINT TRIGGER allocated AFTER UPDATE ON talent.operation
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (
    (NEW.amount, NEW.account_id, NEW.state, NEW.booked_on, NEW.value_on)
    IS DISTINCT FROM (OLD.amount, OLD.account_id, OLD.state, OLD.booked_on, OLD.value_on))
  EXECUTE FUNCTION talent.check_allocation();

REVOKE ALL ON FUNCTION talent.check_own_import(), talent.check_bank_locked(), talent.check_linked(),
  talent.check_allocation() FROM PUBLIC;
ALTER FUNCTION talent.check_allocation() OWNER TO talent_policy;
GRANT SELECT ON talent.bank_line, talent.allocation TO talent_policy;

GRANT SELECT, INSERT, DELETE ON talent.import, talent.import_row, talent.import_account, talent.bank_line TO talent_app;
GRANT UPDATE (state, mapping, seq, done_at) ON talent.import TO talent_app;
GRANT UPDATE (account_id, decision, reason, targets, choice) ON talent.import_row TO talent_app;
GRANT UPDATE (account_id) ON talent.import_account TO talent_app;
GRANT SELECT, DELETE ON talent.allocation TO talent_app;
GRANT INSERT (space_id, line_id, operation_id, account_id, currency, amount, method, author)
  ON talent.allocation TO talent_app;

ALTER TABLE talent.import         ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.import_row     ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.import_account ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.bank_line      ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.allocation     ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;

CREATE POLICY author ON talent.import TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND talent.is_member()
    AND author = nullif(current_setting('app.user_id', true), '')::uuid);
-- The policy of import applies to the subquery. An account is named only by who edits it: anything
-- else, hidden or unknown, gets one answer.
CREATE POLICY author ON talent.import_row TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND EXISTS (SELECT FROM talent.import i WHERE i.space_id = import_row.space_id AND i.id = import_row.import_id))
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND EXISTS (SELECT FROM talent.import i WHERE i.space_id = import_row.space_id AND i.id = import_row.import_id)
    AND (account_id IS NULL OR account_id IN (SELECT talent.accounts_at(3::smallint))));
CREATE POLICY author ON talent.import_account TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND EXISTS (SELECT FROM talent.import i WHERE i.space_id = import_account.space_id AND i.id = import_account.import_id))
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND EXISTS (SELECT FROM talent.import i WHERE i.space_id = import_account.space_id AND i.id = import_account.import_id)
    AND (account_id IS NULL OR account_id IN (SELECT talent.accounts_at(3::smallint))));

CREATE POLICY read ON talent.bank_line FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint)));
CREATE POLICY add ON talent.bank_line FOR INSERT TO talent_app
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));
CREATE POLICY remove ON talent.bank_line FOR DELETE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));

CREATE POLICY read ON talent.allocation FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint)));
CREATE POLICY add ON talent.allocation FOR INSERT TO talent_app
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint))
    AND author = nullif(current_setting('app.user_id', true), '')::uuid);
CREATE POLICY remove ON talent.allocation FOR DELETE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));
