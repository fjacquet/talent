-- +goose Up

-- The database keeps the books balanced and hides what a member may not see, whatever the Go code does.
-- A policy asks one question: the caller's level on the account that carries the row.
-- 1 balance, 2 read, 3 edit, 4 holder.
-- The checks take a lock and then look again, so they refuse any isolation but read committed.

-- Text search ignores accents. A trusted extension: the owner of the database may create it.
CREATE EXTENSION IF NOT EXISTS unaccent SCHEMA public;

CREATE TABLE talent.account (
  space_id  uuid        NOT NULL REFERENCES talent.space,
  id        uuid        NOT NULL,
  name      text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
  type      text        NOT NULL CHECK (type IN ('current', 'savings', 'cash', 'card', 'asset')),
  currency  text        NOT NULL REFERENCES talent.currency,
  closed_at timestamptz,
  PRIMARY KEY (space_id, id),
  UNIQUE (space_id, id, currency)
);

CREATE TABLE talent.account_private (
  space_id        uuid    NOT NULL,
  account_id      uuid    NOT NULL,
  iban            text,
  note            text,
  opening_balance numeric NOT NULL,
  opening_date    date    NOT NULL CONSTRAINT date_range CHECK (opening_date BETWEEN '1900-01-01' AND '2200-12-31'),
  PRIMARY KEY (space_id, account_id),
  FOREIGN KEY (space_id, account_id) REFERENCES talent.account ON DELETE CASCADE
);

CREATE TABLE talent.account_access (
  space_id   uuid     NOT NULL,
  account_id uuid     NOT NULL,
  user_id    uuid     NOT NULL,
  level      smallint NOT NULL CHECK (level BETWEEN 1 AND 4),
  PRIMARY KEY (space_id, account_id, user_id),
  FOREIGN KEY (space_id, account_id) REFERENCES talent.account ON DELETE CASCADE,
  FOREIGN KEY (space_id, user_id) REFERENCES talent.membership ON DELETE CASCADE
);
CREATE INDEX ON talent.account_access (space_id, user_id);

-- How one person arranges the accounts.
CREATE TABLE talent.account_view (
  space_id   uuid    NOT NULL,
  user_id    uuid    NOT NULL,
  account_id uuid    NOT NULL,
  group_name text    CHECK (char_length(group_name) BETWEEN 1 AND 100),
  position   integer NOT NULL DEFAULT 0,
  hidden     boolean NOT NULL DEFAULT false,
  in_total   boolean NOT NULL DEFAULT true,
  PRIMARY KEY (space_id, user_id, account_id),
  FOREIGN KEY (space_id, account_id) REFERENCES talent.account ON DELETE CASCADE,
  FOREIGN KEY (space_id, user_id) REFERENCES talent.membership ON DELETE CASCADE
);
CREATE INDEX ON talent.account_view (space_id, account_id);

CREATE TABLE talent.category (
  space_id  uuid NOT NULL REFERENCES talent.space,
  id        uuid NOT NULL,
  name      text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
  sense     text NOT NULL CHECK (sense IN ('expense', 'income', 'both')),
  parent_id uuid,
  PRIMARY KEY (space_id, id),
  FOREIGN KEY (space_id, parent_id) REFERENCES talent.category
);
CREATE INDEX ON talent.category (space_id, parent_id);

-- No unique name: it would tell a member that another one has a private payee of that name.
CREATE TABLE talent.payee (
  space_id uuid    NOT NULL REFERENCES talent.space,
  id       uuid    NOT NULL,
  name     text    NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
  owner_id uuid    NOT NULL REFERENCES talent.app_user,
  shared   boolean NOT NULL DEFAULT false,
  PRIMARY KEY (space_id, id)
);

CREATE TABLE talent.operation (
  space_id          uuid    NOT NULL,
  id                uuid    NOT NULL,
  account_id        uuid    NOT NULL,
  currency          text    NOT NULL,
  amount            numeric NOT NULL,
  operated_on       date    CHECK (operated_on BETWEEN '1900-01-01' AND '2200-12-31'),
  booked_on         date    CHECK (booked_on BETWEEN '1900-01-01' AND '2200-12-31'),
  value_on          date    CHECK (value_on BETWEEN '1900-01-01' AND '2200-12-31'),
  op_date           date    GENERATED ALWAYS AS (coalesce(operated_on, booked_on)) STORED,
  book_date         date    GENERATED ALWAYS AS (coalesce(booked_on, operated_on)) STORED,
  original_amount   numeric,
  original_currency text    REFERENCES talent.currency,
  printed_rate      numeric CHECK (printed_rate > 0 AND printed_rate < 1e15),
  state             text    NOT NULL CHECK (state IN ('planned', 'posted', 'cancelled')),
  cleared_by        uuid    REFERENCES talent.app_user,
  cleared_at        timestamptz,
  statement_id      uuid,
  payee_id          uuid,
  note              text,
  created_by        uuid    NOT NULL REFERENCES talent.app_user,
  version           integer NOT NULL DEFAULT 1,
  PRIMARY KEY (space_id, id),
  UNIQUE (space_id, id, account_id, currency),
  FOREIGN KEY (space_id, account_id, currency) REFERENCES talent.account (space_id, id, currency),
  FOREIGN KEY (space_id, payee_id) REFERENCES talent.payee,
  CHECK (operated_on IS NOT NULL OR booked_on IS NOT NULL),
  CHECK ((original_amount IS NULL) = (original_currency IS NULL)),
  CHECK ((cleared_by IS NULL) = (cleared_at IS NULL))
);
CREATE INDEX ON talent.operation (space_id, account_id, op_date);
CREATE INDEX ON talent.operation (space_id, payee_id);

-- account_id and currency repeat the operation's, so that a policy needs no join.
CREATE TABLE talent.split (
  space_id     uuid     NOT NULL,
  id           uuid     NOT NULL,
  operation_id uuid     NOT NULL,
  account_id   uuid     NOT NULL,
  currency     text     NOT NULL,
  amount       numeric  NOT NULL,
  kind         text     NOT NULL CHECK (kind IN ('category', 'transfer', 'adjustment')),
  category_id  uuid,
  -- Shared by the two sides of a transfer. A table of transfers would show the private ones.
  transfer_id  uuid,
  refund       boolean  NOT NULL DEFAULT false,
  position     smallint NOT NULL DEFAULT 0,
  note         text,
  PRIMARY KEY (space_id, id),
  FOREIGN KEY (space_id, operation_id, account_id, currency)
    REFERENCES talent.operation (space_id, id, account_id, currency) ON UPDATE CASCADE ON DELETE CASCADE,
  FOREIGN KEY (space_id, category_id) REFERENCES talent.category,
  CHECK (kind = 'category' OR category_id IS NULL),
  CHECK ((kind = 'transfer') = (transfer_id IS NOT NULL))
);
CREATE INDEX ON talent.split (space_id, operation_id);
CREATE INDEX ON talent.split (space_id, category_id);
CREATE INDEX ON talent.split (space_id, transfer_id);
-- account_id is in the key so that a line hung on a hidden operation fails as on any other:
-- a unique index answers before the foreign key does.
CREATE UNIQUE INDEX split_one_transfer ON talent.split (space_id, operation_id, account_id) WHERE kind = 'transfer';

-- account_id: the row follows the rights on that account. owner_id: the row is personal.
CREATE TABLE talent.change_log (
  space_id   uuid        NOT NULL REFERENCES talent.space,
  seq        bigint      NOT NULL,
  object     text        NOT NULL,
  object_id  uuid        NOT NULL,
  account_id uuid,
  owner_id   uuid        REFERENCES talent.app_user,
  action     text        NOT NULL,
  author     uuid        NOT NULL REFERENCES talent.app_user,
  at         timestamptz NOT NULL DEFAULT now(),
  before     jsonb,
  after      jsonb,
  version    integer,
  -- On the rows of an undo, the number of the action it undid.
  undoes     bigint,
  -- What the API calls an action: random, so that it says nothing of the others, as seq would.
  -- next_seq draws one per transaction.
  action_ref uuid        NOT NULL DEFAULT coalesce(nullif(current_setting('app.action_ref', true), '')::uuid, gen_random_uuid()),
  -- A move writes one row per account, each with its own side.
  UNIQUE NULLS NOT DISTINCT (space_id, seq, object_id, account_id),
  CHECK (account_id IS NULL OR owner_id IS NULL)
);
CREATE INDEX ON talent.change_log (space_id, object_id, seq);
CREATE INDEX ON talent.change_log (space_id, action_ref);

CREATE VIEW talent.posting WITH (security_invoker = true) AS
  SELECT space_id, id AS operation_id, account_id AS carrier_id, currency, state,
         'account' AS ledger, account_id AS target_id, amount
  FROM talent.operation
  UNION ALL
  SELECT s.space_id, s.operation_id, s.account_id, s.currency, o.state,
         s.kind, coalesce(s.category_id, s.transfer_id), -s.amount
  FROM talent.split s JOIN talent.operation o ON (o.space_id, o.id) = (s.space_id, s.operation_id);

-- A check locks, then reads what the others committed. A transaction holding an older snapshot
-- would read nothing new: it is refused, serializable included, which nobody has tested.
-- +goose StatementBegin
CREATE FUNCTION talent.require_read_committed() RETURNS void
LANGUAGE plpgsql SET search_path = talent, pg_temp AS $$
BEGIN
  IF current_setting('transaction_isolation') <> 'read committed' THEN
    RAISE EXCEPTION 'isolation_level' USING ERRCODE = '25001';
  END IF;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION talent.accounts_at(min smallint) RETURNS SETOF uuid
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  SELECT a.account_id
  FROM account_access a JOIN membership m USING (space_id, user_id)
  WHERE a.space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND a.user_id  = nullif(current_setting('app.user_id',  true), '')::uuid
    AND a.level >= min
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION talent.balance_today(acc uuid) RETURNS numeric
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  SELECT p.opening_balance + coalesce((SELECT sum(o.amount) FROM operation o
    WHERE o.space_id = p.space_id AND o.account_id = p.account_id AND o.state = 'posted'), 0)
  FROM account_private p
  WHERE p.space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND p.account_id = acc AND acc IN (SELECT accounts_at(1::smallint))
$$;
-- +goose StatementEnd

-- Answers only to someone who reads one side; says nothing more about the other.
-- +goose StatementBegin
CREATE FUNCTION talent.transfer_state(tid uuid) RETURNS text
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  r record;
BEGIN
  SELECT count(*) n, bool_or(s.account_id IN (SELECT accounts_at(2::smallint))) seen INTO r
  FROM split s JOIN operation o ON (o.space_id, o.id) = (s.space_id, s.operation_id)
  WHERE s.space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND s.transfer_id = tid AND o.state <> 'cancelled';
  IF r.seen IS NOT TRUE THEN
    RETURN NULL;
  END IF;
  IF r.n > 2 THEN
    RAISE EXCEPTION 'transfer_invalid' USING ERRCODE = '23514';
  END IF;
  RETURN CASE WHEN r.n = 2 THEN 'complete' ELSE 'awaiting' END;
END $$;
-- +goose StatementEnd

-- The space row is the lock that keeps the numbers of a space in the order of the commits.
-- +goose StatementBegin
CREATE FUNCTION talent.next_seq() RETURNS bigint
LANGUAGE sql VOLATILE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  SELECT set_config('app.action_ref', gen_random_uuid()::text, true);
  UPDATE space SET last_seq = last_seq + 1
  WHERE id = nullif(current_setting('app.space_id', true), '')::uuid AND is_member()
  RETURNING last_seq
$$;
-- +goose StatementEnd

-- An id stays taken after its deletion, out of sight included: says no more than that.
-- +goose StatementBegin
CREATE FUNCTION talent.operation_id_used(p_id uuid) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  SELECT is_member() AND EXISTS (SELECT FROM change_log
    WHERE space_id = nullif(current_setting('app.space_id', true), '')::uuid
      AND object = 'operation' AND object_id = p_id)
$$;
-- +goose StatementEnd

-- A transfer id is never used twice, out of sight included: says no more than that.
-- +goose StatementBegin
CREATE FUNCTION talent.transfer_id_used(p_id uuid) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  SELECT is_member() AND (EXISTS (SELECT FROM split
      WHERE space_id = nullif(current_setting('app.space_id', true), '')::uuid AND transfer_id = p_id)
    OR EXISTS (SELECT FROM change_log, jsonb_build_object('splits', jsonb_build_array(jsonb_build_object('transfer_id', p_id))) x
      WHERE space_id = nullif(current_setting('app.space_id', true), '')::uuid
        AND object = 'operation' AND (after @> x OR before @> x)))
$$;
-- +goose StatementEnd

-- The number of the caller's next action to undo, older than p_before when given. One that nothing can
-- ever bring back is passed over, so that it does not hold back the older ones: on an account that they
-- may no longer edit or that is gone, on an operation deleted with its account, or on an operation where
-- it, or a later action still standing, would have to restore a category that is gone.
-- +goose StatementBegin
CREATE FUNCTION talent.last_undoable(p_before bigint) RETURNS bigint
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  SELECT c.seq FROM change_log c
  WHERE c.space_id = nullif(current_setting('app.space_id', true), '')::uuid AND is_member()
    AND c.author = nullif(current_setting('app.user_id', true), '')::uuid
    AND c.object = 'operation' AND c.undoes IS NULL AND (p_before IS NULL OR c.seq < p_before)
    AND NOT EXISTS (SELECT FROM change_log u
      WHERE u.space_id = c.space_id AND u.undoes = c.seq AND u.author = c.author)
    AND NOT EXISTS (SELECT FROM change_log x
      WHERE x.space_id = c.space_id AND x.seq = c.seq AND x.account_id NOT IN (SELECT accounts_at(3::smallint)))
    AND NOT EXISTS (SELECT FROM change_log x
      CROSS JOIN LATERAL (SELECT l.account_id, l.after FROM change_log l
        WHERE l.space_id = x.space_id AND l.object = 'operation' AND l.object_id = x.object_id
        ORDER BY l.seq DESC, l.after IS NULL LIMIT 1) latest
      WHERE x.space_id = c.space_id AND x.seq = c.seq AND latest.after IS NULL
        AND NOT EXISTS (SELECT FROM account a WHERE a.space_id = c.space_id AND a.id = latest.account_id))
    AND NOT EXISTS (SELECT FROM change_log x
      JOIN change_log l ON l.space_id = x.space_id AND l.object = 'operation' AND l.object_id = x.object_id
        AND l.seq >= x.seq AND l.undoes IS NULL
      CROSS JOIN LATERAL jsonb_array_elements(l.before -> 'splits') line
      WHERE x.space_id = c.space_id AND x.seq = c.seq AND line ->> 'category_id' IS NOT NULL
        AND NOT EXISTS (SELECT FROM category g
          WHERE g.space_id = c.space_id AND g.id = (line ->> 'category_id')::uuid)
        AND NOT EXISTS (SELECT FROM change_log u
          WHERE u.space_id = l.space_id AND u.undoes = l.seq AND u.author = l.author))
  ORDER BY c.seq DESC LIMIT 1
$$;
-- +goose StatementEnd

-- The only way to create an account: its creator holds no right on it before it exists.
-- +goose StatementBegin
CREATE FUNCTION talent.create_account(p_id uuid, p_name text, p_type text, p_currency text,
  p_iban text, p_note text, p_opening_balance numeric, p_opening_date date) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := nullif(current_setting('app.space_id', true), '')::uuid;
BEGIN
  IF NOT is_member() THEN
    RAISE EXCEPTION 'not_found' USING ERRCODE = '42501';
  END IF;
  -- The id of a deleted account would open its history to the new holder.
  IF EXISTS (SELECT FROM change_log WHERE space_id = sid AND account_id = p_id) THEN
    RAISE EXCEPTION 'id_unavailable' USING ERRCODE = '23505';
  END IF;
  BEGIN
    INSERT INTO account (space_id, id, name, type, currency) VALUES (sid, p_id, p_name, p_type, p_currency);
  EXCEPTION WHEN unique_violation THEN
    RAISE EXCEPTION 'id_unavailable' USING ERRCODE = '23505';
  END;
  INSERT INTO account_private (space_id, account_id, iban, note, opening_balance, opening_date)
    VALUES (sid, p_id, p_iban, p_note, p_opening_balance, p_opening_date);
  INSERT INTO account_access (space_id, account_id, user_id, level)
    VALUES (sid, p_id, current_setting('app.user_id')::uuid, 4);
END $$;
-- +goose StatementEnd

-- Runs before row-level security: it must read as the caller, never more.
-- +goose StatementBegin
CREATE FUNCTION talent.check_amount() RETURNS trigger
LANGUAGE plpgsql SET search_path = talent, pg_temp AS $$
DECLARE
  amounts numeric[];
  codes   text[];
BEGIN
  IF TG_TABLE_NAME = 'operation' THEN
    amounts := ARRAY[NEW.amount, NEW.original_amount];
    codes := ARRAY[NEW.currency, NEW.original_currency];
  ELSIF TG_TABLE_NAME = 'split' THEN
    amounts := ARRAY[NEW.amount];
    codes := ARRAY[NEW.currency];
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

-- A payee the caller does not see, or one that does not exist: the same refusal.
-- Otherwise a member could share another one's private payee by guessing its id.
-- +goose StatementBegin
CREATE FUNCTION talent.check_payee() RETURNS trigger
LANGUAGE plpgsql SET search_path = talent, pg_temp AS $$
BEGIN
  IF NOT EXISTS (SELECT FROM payee WHERE space_id = NEW.space_id AND id = NEW.payee_id) THEN
    RAISE EXCEPTION 'not_found' USING ERRCODE = '23503';
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION talent.keep_shared() RETURNS trigger
LANGUAGE plpgsql SET search_path = talent, pg_temp AS $$
BEGIN
  NEW.shared := OLD.shared OR NEW.shared;
  RETURN NEW;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION talent.check_category() RETURNS trigger
LANGUAGE plpgsql SET search_path = talent, pg_temp AS $$
BEGIN
  PERFORM require_read_committed();
  PERFORM pg_advisory_xact_lock(hashtextextended('category:' || NEW.space_id, 0));
  IF NEW.parent_id = NEW.id
     OR EXISTS (SELECT FROM category WHERE space_id = NEW.space_id AND id = NEW.parent_id AND parent_id IS NOT NULL)
     OR EXISTS (SELECT FROM category WHERE space_id = NEW.space_id AND parent_id = NEW.id) THEN
    RAISE EXCEPTION 'category_depth' USING ERRCODE = '23514';
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- What may no longer change: locked operations, closed accounts, and the past before the opening.
-- It runs AFTER the row, so row-level security has already refused what the caller cannot write:
-- these messages never speak of a hidden account.
-- +goose StatementBegin
CREATE FUNCTION talent.check_locked() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  free constant text[] := '{note,payee_id,version,op_date,book_date}';
  r record;
BEGIN
  PERFORM require_read_committed();
  IF TG_TABLE_NAME = 'account' THEN
    -- Closing waits for the operations being written, and they wait for it.
    PERFORM pg_advisory_xact_lock(hashtextextended('account:' || NEW.id, 0));

  ELSIF TG_TABLE_NAME = 'account_private' THEN
    PERFORM pg_advisory_xact_lock(hashtextextended('account:' || NEW.account_id, 0));
    IF (NEW.opening_balance, NEW.opening_date) IS DISTINCT FROM (OLD.opening_balance, OLD.opening_date)
       AND EXISTS (SELECT FROM account WHERE space_id = NEW.space_id AND id = NEW.account_id AND closed_at IS NOT NULL) THEN
      RAISE EXCEPTION 'account_closed' USING ERRCODE = '23514';
    END IF;
    IF EXISTS (SELECT FROM operation
               WHERE space_id = NEW.space_id AND account_id = NEW.account_id AND booked_on < NEW.opening_date) THEN
      RAISE EXCEPTION 'before_opening' USING ERRCODE = '23514';
    END IF;

  ELSIF TG_TABLE_NAME = 'operation' THEN
    IF OLD.statement_id IS NOT NULL AND (TG_OP = 'DELETE' OR
       (NEW.amount, NEW.currency, NEW.account_id, NEW.operated_on, NEW.booked_on, NEW.value_on, NEW.state)
       IS DISTINCT FROM
       (OLD.amount, OLD.currency, OLD.account_id, OLD.operated_on, OLD.booked_on, OLD.value_on, OLD.state)) THEN
      RAISE EXCEPTION 'operation_locked' USING ERRCODE = '23514';
    END IF;
    -- A statement only holds posted operations.
    IF NEW.statement_id IS NOT NULL AND NEW.state <> 'posted' THEN
      RAISE EXCEPTION 'operation_locked' USING ERRCODE = '23514';
    END IF;
    PERFORM pg_advisory_xact_lock_shared(hashtextextended('account:' || a, 0))
      FROM (SELECT DISTINCT unnest(ARRAY[OLD.account_id, NEW.account_id]) a ORDER BY 1) x WHERE a IS NOT NULL;
    IF (TG_OP <> 'UPDATE' OR to_jsonb(NEW) - free IS DISTINCT FROM to_jsonb(OLD) - free)
       AND EXISTS (SELECT FROM account WHERE space_id = coalesce(NEW.space_id, OLD.space_id)
                   AND id IN (OLD.account_id, NEW.account_id) AND closed_at IS NOT NULL) THEN
      RAISE EXCEPTION 'account_closed' USING ERRCODE = '23514';
    END IF;
    IF TG_OP <> 'DELETE' AND EXISTS (SELECT FROM account_private
       WHERE space_id = NEW.space_id AND account_id = NEW.account_id AND NEW.booked_on < opening_date) THEN
      RAISE EXCEPTION 'before_opening' USING ERRCODE = '23514';
    END IF;

  ELSE -- split: transfer and adjustment lines are frozen, so no line leaves or enters the categories.
    -- Category lines may be rearranged; check_operation keeps their total.
    IF (TG_OP <> 'INSERT' AND OLD.kind <> 'category' OR TG_OP <> 'DELETE' AND NEW.kind <> 'category')
       AND (TG_OP <> 'UPDATE' OR (NEW.kind, NEW.amount, NEW.transfer_id, NEW.operation_id)
            IS DISTINCT FROM (OLD.kind, OLD.amount, OLD.transfer_id, OLD.operation_id)) THEN
      SELECT o.statement_id IS NOT NULL AS locked, a.closed_at IS NOT NULL AS closed INTO r
      FROM operation o JOIN account a ON (a.space_id, a.id) = (o.space_id, o.account_id)
      WHERE o.space_id = coalesce(NEW.space_id, OLD.space_id)
        AND o.id = coalesce(NEW.operation_id, OLD.operation_id)
        AND o.account_id = coalesce(NEW.account_id, OLD.account_id);
      IF r.locked THEN
        RAISE EXCEPTION 'operation_locked' USING ERRCODE = '23514';
      END IF;
      IF r.closed THEN
        RAISE EXCEPTION 'account_closed' USING ERRCODE = '23514';
      END IF;
    END IF;
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- The only way to delete a category. It moves every line, those of hidden accounts included, and answers
-- the same whether there were any.
-- +goose StatementBegin
CREATE FUNCTION talent.delete_category(p_id uuid, p_replacement uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := nullif(current_setting('app.space_id', true), '')::uuid;
  old_sense text;
BEGIN
  PERFORM require_read_committed();
  IF NOT is_member() THEN
    RAISE EXCEPTION 'not_found' USING ERRCODE = '42501';
  END IF;
  -- The lock of check_category: no child may appear meanwhile.
  PERFORM pg_advisory_xact_lock(hashtextextended('category:' || sid, 0));
  SELECT sense INTO old_sense FROM category WHERE space_id = sid AND id = p_id;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'not_found' USING ERRCODE = '23503';
  END IF;
  IF EXISTS (SELECT FROM category WHERE space_id = sid AND parent_id = p_id) THEN
    RAISE EXCEPTION 'category_has_children' USING ERRCODE = '23503';
  END IF;
  IF p_replacement IS NOT NULL AND (p_replacement = p_id OR NOT EXISTS
     (SELECT FROM category WHERE space_id = sid AND id = p_replacement AND sense = old_sense)) THEN
    RAISE EXCEPTION 'category_replacement' USING ERRCODE = '23514';
  END IF;
  UPDATE split SET category_id = p_replacement WHERE space_id = sid AND category_id = p_id;
  DELETE FROM category WHERE space_id = sid AND id = p_id;
END $$;
-- +goose StatementEnd

-- The end-of-transaction checks of a space take one lock, then look: of two transactions, the second
-- sees what the first committed. One lock per space, so no two of them can wait for each other.

-- +goose StatementBegin
CREATE FUNCTION talent.check_operation() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := coalesce(NEW.space_id, OLD.space_id);
  ids uuid[];
  oid uuid;
  r record;
BEGIN
  PERFORM require_read_committed();
  IF TG_TABLE_NAME = 'operation' THEN
    ids := ARRAY[NEW.id];
  ELSE
    ids := ARRAY[OLD.operation_id, NEW.operation_id];
  END IF;
  PERFORM pg_advisory_xact_lock(hashtextextended(sid::text, 0));
  FOREACH oid IN ARRAY ids LOOP
    SELECT o.amount, o.statement_id IS NOT NULL AS locked, a.closed_at IS NOT NULL AS closed,
           (SELECT sum(s.amount) FROM split s WHERE s.space_id = sid AND s.operation_id = oid) AS total INTO r
    FROM operation o JOIN account a ON (a.space_id, a.id) = (o.space_id, o.account_id)
    WHERE o.space_id = sid AND o.id = oid;
    -- No line at all leaves total null.
    IF FOUND AND r.total IS DISTINCT FROM r.amount THEN
      RAISE EXCEPTION '%', CASE WHEN r.locked THEN 'operation_locked' WHEN r.closed THEN 'account_closed'
        ELSE 'operation_unbalanced' END USING ERRCODE = '23514';
    END IF;
  END LOOP;
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- At most two sides not cancelled; two sides need edit rights on both, two accounts, opposite signs,
-- and equal amounts in one currency. A side that comes back needs no right on the other one: the
-- history shows that it was a live side of this transfer, on this account and with this amount, before
-- this action. That history is what the application wrote: who can run any SQL as talent_app can write
-- a row that says so, and this check does not stop them.
-- +goose StatementBegin
CREATE FUNCTION talent.check_transfer() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := NEW.space_id;
  ids uuid[];
  tid uuid;
  side uuid;
  r record;
BEGIN
  PERFORM require_read_committed();
  PERFORM pg_advisory_xact_lock(hashtextextended(sid::text, 0));
  IF TG_TABLE_NAME = 'operation' THEN
    side := NEW.id;
    SELECT array_agg(transfer_id) INTO ids FROM split
      WHERE space_id = sid AND operation_id = NEW.id AND transfer_id IS NOT NULL;
  ELSE
    side := NEW.operation_id;
    ids := ARRAY[NEW.transfer_id];
  END IF;
  FOREACH tid IN ARRAY coalesce(ids, '{}') LOOP
    SELECT count(*) n, count(DISTINCT s.account_id) a, count(DISTINCT s.currency) c,
           sum(s.amount) t, min(s.amount) lo, max(s.amount) hi,
           bool_and(s.account_id IN (SELECT accounts_at(3::smallint))) mine INTO r
    FROM split s JOIN operation o ON (o.space_id, o.id) = (s.space_id, s.operation_id)
    WHERE s.space_id = sid AND s.transfer_id = tid AND o.state <> 'cancelled';
    IF r.n = 2 AND NOT r.mine THEN
      r.mine := EXISTS (SELECT FROM split s
        JOIN space sp ON sp.id = s.space_id
        JOIN change_log c ON c.space_id = s.space_id AND c.object = 'operation' AND c.object_id = s.operation_id
          AND c.account_id = s.account_id AND c.seq < sp.last_seq AND c.before->>'state' <> 'cancelled'
        WHERE s.space_id = sid AND s.operation_id = side AND s.transfer_id = tid
          AND s.account_id IN (SELECT accounts_at(3::smallint))
          AND c.before @> jsonb_build_object('splits', jsonb_build_array(jsonb_build_object(
            'transfer_id', tid, 'amount', jsonb_build_object('amount', s.amount::text)))));
    END IF;
    IF r.n > 2 OR (r.n = 2 AND (NOT r.mine OR r.a <> 2 OR r.lo >= 0 OR r.hi <= 0
                                OR (r.c = 1 AND r.t <> 0))) THEN
      RAISE EXCEPTION 'transfer_invalid' USING ERRCODE = '23514';
    END IF;
  END LOOP;
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION talent.check_last_holder() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
BEGIN
  PERFORM require_read_committed();
  PERFORM pg_advisory_xact_lock(hashtextextended(OLD.space_id::text, 0));
  IF EXISTS (SELECT FROM account WHERE space_id = OLD.space_id AND id = OLD.account_id)
     AND NOT EXISTS (SELECT FROM account_access
                     WHERE space_id = OLD.space_id AND account_id = OLD.account_id AND level = 4) THEN
    RAISE EXCEPTION 'last_holder' USING ERRCODE = '23514';
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- A space that still exists keeps an administrator.
-- +goose StatementBegin
CREATE FUNCTION talent.check_last_admin() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
BEGIN
  PERFORM require_read_committed();
  PERFORM pg_advisory_xact_lock(hashtextextended(OLD.space_id::text, 0));
  IF EXISTS (SELECT FROM space WHERE id = OLD.space_id)
     AND NOT EXISTS (SELECT FROM membership WHERE space_id = OLD.space_id AND role = 'admin') THEN
    RAISE EXCEPTION 'last_admin' USING ERRCODE = '23514';
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- A payee used on an account that someone else reads becomes common, for good.
-- +goose StatementBegin
CREATE FUNCTION talent.share_payees() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  op uuid;
  acc uuid;
BEGIN
  PERFORM require_read_committed();
  IF TG_TABLE_NAME = 'operation' THEN
    op := NEW.id;
  ELSE
    acc := NEW.account_id;
  END IF;
  -- Of an operation and a new reader written at the same time, the second sees the first.
  PERFORM pg_advisory_xact_lock(hashtextextended(NEW.space_id::text, 0));
  UPDATE payee p SET shared = true
  FROM operation o JOIN account_access a USING (space_id, account_id)
  WHERE p.space_id = NEW.space_id AND NOT p.shared
    AND o.space_id = p.space_id AND o.payee_id = p.id AND (o.id = op OR o.account_id = acc)
    AND a.user_id <> p.owner_id AND a.level >= 2;
  RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER amount BEFORE INSERT OR UPDATE ON talent.operation
  FOR EACH ROW EXECUTE FUNCTION talent.check_amount();
CREATE TRIGGER amount BEFORE INSERT OR UPDATE ON talent.split
  FOR EACH ROW EXECUTE FUNCTION talent.check_amount();
CREATE TRIGGER amount BEFORE INSERT OR UPDATE ON talent.account_private
  FOR EACH ROW EXECUTE FUNCTION talent.check_amount();
CREATE TRIGGER amount BEFORE UPDATE OF currency ON talent.account
  FOR EACH ROW EXECUTE FUNCTION talent.check_amount();
CREATE TRIGGER payee_insert BEFORE INSERT ON talent.operation
  FOR EACH ROW WHEN (NEW.payee_id IS NOT NULL) EXECUTE FUNCTION talent.check_payee();
CREATE TRIGGER payee_update BEFORE UPDATE ON talent.operation
  FOR EACH ROW WHEN (NEW.payee_id IS NOT NULL AND NEW.payee_id IS DISTINCT FROM OLD.payee_id)
  EXECUTE FUNCTION talent.check_payee();
CREATE TRIGGER keep_shared BEFORE UPDATE ON talent.payee
  FOR EACH ROW EXECUTE FUNCTION talent.keep_shared();
CREATE TRIGGER depth AFTER INSERT OR UPDATE OF parent_id ON talent.category
  FOR EACH ROW WHEN (NEW.parent_id IS NOT NULL) EXECUTE FUNCTION talent.check_category();

CREATE TRIGGER locked AFTER INSERT OR UPDATE OR DELETE ON talent.operation
  FOR EACH ROW EXECUTE FUNCTION talent.check_locked();
CREATE TRIGGER locked AFTER INSERT OR UPDATE OR DELETE ON talent.split
  FOR EACH ROW EXECUTE FUNCTION talent.check_locked();
CREATE TRIGGER locked AFTER UPDATE OF closed_at ON talent.account
  FOR EACH ROW EXECUTE FUNCTION talent.check_locked();
CREATE TRIGGER locked AFTER UPDATE OF opening_balance, opening_date ON talent.account_private
  FOR EACH ROW EXECUTE FUNCTION talent.check_locked();

CREATE CONSTRAINT TRIGGER balanced AFTER INSERT OR UPDATE ON talent.operation
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION talent.check_operation();
CREATE CONSTRAINT TRIGGER balanced AFTER INSERT OR UPDATE OR DELETE ON talent.split
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION talent.check_operation();
CREATE CONSTRAINT TRIGGER transfer_new AFTER INSERT ON talent.split
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.transfer_id IS NOT NULL)
  EXECUTE FUNCTION talent.check_transfer();
CREATE CONSTRAINT TRIGGER transfer_changed AFTER UPDATE ON talent.split
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.transfer_id IS NOT NULL AND
    (NEW.transfer_id, NEW.amount, NEW.account_id) IS DISTINCT FROM (OLD.transfer_id, OLD.amount, OLD.account_id))
  EXECUTE FUNCTION talent.check_transfer();
CREATE CONSTRAINT TRIGGER transfer_restored AFTER UPDATE ON talent.operation
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (OLD.state = 'cancelled' AND NEW.state <> 'cancelled')
  EXECUTE FUNCTION talent.check_transfer();
CREATE CONSTRAINT TRIGGER last_holder AFTER UPDATE OR DELETE ON talent.account_access
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION talent.check_last_holder();
CREATE CONSTRAINT TRIGGER last_admin AFTER UPDATE OR DELETE ON talent.membership
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (OLD.role = 'admin') EXECUTE FUNCTION talent.check_last_admin();
CREATE CONSTRAINT TRIGGER share_on_use AFTER INSERT OR UPDATE OF payee_id, account_id ON talent.operation
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.payee_id IS NOT NULL)
  EXECUTE FUNCTION talent.share_payees();
CREATE CONSTRAINT TRIGGER share_on_access AFTER INSERT OR UPDATE ON talent.account_access
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.level >= 2)
  EXECUTE FUNCTION talent.share_payees();

-- No function is callable by everyone; the definers belong to talent_policy.
REVOKE ALL ON FUNCTION talent.accounts_at(smallint), talent.balance_today(uuid), talent.transfer_state(uuid),
  talent.next_seq(), talent.create_account(uuid, text, text, text, text, text, numeric, date),
  talent.check_amount(), talent.check_payee(), talent.keep_shared(), talent.check_category(),
  talent.check_locked(), talent.check_operation(), talent.check_transfer(), talent.check_last_holder(),
  talent.check_last_admin(), talent.share_payees(), talent.delete_category(uuid, uuid), talent.require_read_committed(),
  talent.operation_id_used(uuid), talent.transfer_id_used(uuid), talent.last_undoable(bigint) FROM PUBLIC;
-- The checks call it as their own role: talent_policy, or the caller for check_category.
GRANT EXECUTE ON FUNCTION talent.require_read_committed() TO talent_app, talent_policy;
GRANT EXECUTE ON FUNCTION talent.accounts_at(smallint), talent.balance_today(uuid), talent.transfer_state(uuid),
  talent.next_seq(), talent.create_account(uuid, text, text, text, text, text, numeric, date),
  talent.delete_category(uuid, uuid), talent.operation_id_used(uuid), talent.transfer_id_used(uuid),
  talent.last_undoable(bigint) TO talent_app;
ALTER FUNCTION talent.accounts_at(smallint) OWNER TO talent_policy;
ALTER FUNCTION talent.balance_today(uuid) OWNER TO talent_policy;
ALTER FUNCTION talent.transfer_state(uuid) OWNER TO talent_policy;
ALTER FUNCTION talent.next_seq() OWNER TO talent_policy;
ALTER FUNCTION talent.create_account(uuid, text, text, text, text, text, numeric, date) OWNER TO talent_policy;
ALTER FUNCTION talent.check_locked() OWNER TO talent_policy;
ALTER FUNCTION talent.check_operation() OWNER TO talent_policy;
ALTER FUNCTION talent.check_transfer() OWNER TO talent_policy;
ALTER FUNCTION talent.check_last_holder() OWNER TO talent_policy;
ALTER FUNCTION talent.check_last_admin() OWNER TO talent_policy;
ALTER FUNCTION talent.share_payees() OWNER TO talent_policy;
ALTER FUNCTION talent.delete_category(uuid, uuid) OWNER TO talent_policy;
ALTER FUNCTION talent.operation_id_used(uuid) OWNER TO talent_policy;
ALTER FUNCTION talent.last_undoable(bigint) OWNER TO talent_policy;
ALTER FUNCTION talent.transfer_id_used(uuid) OWNER TO talent_policy;

-- currency and account: create_account fires check_amount as talent_policy.
GRANT SELECT ON talent.currency, talent.space, talent.account, talent.account_private,
  talent.account_access, talent.operation, talent.split, talent.payee TO talent_policy;
GRANT SELECT (space_id, account_id, seq, object, object_id, author, undoes, before, after) ON talent.change_log TO talent_policy;
GRANT INSERT ON talent.account, talent.account_private, talent.account_access TO talent_policy;
GRANT UPDATE (last_seq) ON talent.space TO talent_policy;
GRANT UPDATE (shared) ON talent.payee TO talent_policy;
GRANT SELECT, DELETE ON talent.category TO talent_policy;
GRANT UPDATE (category_id) ON talent.split TO talent_policy;

-- An UPDATE grant lists the columns that may change: never an id, a space, an author or a currency
-- of an operation. statement_id is not granted until statements exist.
GRANT SELECT, DELETE ON talent.account TO talent_app;
GRANT UPDATE (name, type, currency, closed_at) ON talent.account TO talent_app;
GRANT SELECT ON talent.account_private TO talent_app;
GRANT UPDATE (iban, note, opening_balance, opening_date) ON talent.account_private TO talent_app;
GRANT SELECT, INSERT, DELETE ON talent.account_access TO talent_app;
GRANT UPDATE (level) ON talent.account_access TO talent_app;
GRANT SELECT, INSERT, DELETE ON talent.account_view TO talent_app;
GRANT UPDATE (group_name, position, hidden, in_total) ON talent.account_view TO talent_app;
-- No DELETE: see delete_category.
GRANT SELECT, INSERT ON talent.category TO talent_app;
GRANT UPDATE (name, sense, parent_id) ON talent.category TO talent_app;
-- No DELETE: a refusal would tell that someone uses the payee out of sight.
GRANT SELECT, INSERT ON talent.payee TO talent_app;
GRANT UPDATE (name, shared) ON talent.payee TO talent_app;
GRANT SELECT, DELETE ON talent.operation TO talent_app;
GRANT INSERT (space_id, id, account_id, currency, amount, operated_on, booked_on, value_on,
  original_amount, original_currency, printed_rate, state, cleared_by, cleared_at, payee_id, note,
  created_by, version) ON talent.operation TO talent_app;
GRANT UPDATE (account_id, amount, operated_on, booked_on, value_on, original_amount, original_currency,
  printed_rate, state, cleared_by, cleared_at, payee_id, note, version) ON talent.operation TO talent_app;
GRANT SELECT, INSERT, DELETE ON talent.split TO talent_app;
GRANT UPDATE (amount, kind, category_id, transfer_id, refund, position, note) ON talent.split TO talent_app;
GRANT SELECT ON talent.change_log TO talent_app;
-- Not at: the database dates the history.
GRANT INSERT (space_id, seq, object, object_id, account_id, owner_id, action, author, before, after, version, undoes)
  ON talent.change_log TO talent_app;
GRANT SELECT ON talent.posting TO talent_app;

ALTER TABLE talent.account         ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.account_private ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.account_access  ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.account_view    ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.category        ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.payee           ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.operation       ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.split           ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.change_log      ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;

-- accounts_at already ties the rights to a membership, in the space of the transaction.
CREATE POLICY read ON talent.account FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND id IN (SELECT talent.accounts_at(1::smallint)));
CREATE POLICY change ON talent.account FOR UPDATE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND id IN (SELECT talent.accounts_at(4::smallint)));
CREATE POLICY remove ON talent.account FOR DELETE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND id IN (SELECT talent.accounts_at(4::smallint)));

CREATE POLICY read ON talent.account_private FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint)));
CREATE POLICY change ON talent.account_private FOR UPDATE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(4::smallint)));

CREATE POLICY own ON talent.account_access FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND user_id = nullif(current_setting('app.user_id', true), '')::uuid AND talent.is_member());
CREATE POLICY holder ON talent.account_access TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(4::smallint)));

CREATE POLICY own ON talent.account_view TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND user_id = nullif(current_setting('app.user_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(1::smallint)));

CREATE POLICY member ON talent.category TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND talent.is_member());

CREATE POLICY read ON talent.payee FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND talent.is_member()
    AND (shared OR owner_id = nullif(current_setting('app.user_id', true), '')::uuid));
CREATE POLICY add ON talent.payee FOR INSERT TO talent_app
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND talent.is_member()
    AND owner_id = nullif(current_setting('app.user_id', true), '')::uuid);
CREATE POLICY change ON talent.payee FOR UPDATE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND talent.is_member()
    AND (shared OR owner_id = nullif(current_setting('app.user_id', true), '')::uuid));

CREATE POLICY read ON talent.operation FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint)));
-- USING holds for the row before, and for the row after when it has no WITH CHECK of its own.
CREATE POLICY edit ON talent.operation TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));
-- One's own name, or the author of an operation one deleted and is bringing back.
CREATE POLICY author ON talent.operation AS RESTRICTIVE FOR INSERT TO talent_app
  WITH CHECK (created_by = nullif(current_setting('app.user_id', true), '')::uuid
    OR EXISTS (SELECT FROM talent.change_log c WHERE c.space_id = operation.space_id AND c.object = 'operation'
      AND c.object_id = operation.id AND c.action IN ('delete', 'undo') AND c.after IS NULL
      AND c.author = nullif(current_setting('app.user_id', true), '')::uuid
      AND c.before ->> 'created_by' = operation.created_by::text));

CREATE POLICY read ON talent.split FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint)));
CREATE POLICY edit ON talent.split TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));

CREATE POLICY read ON talent.change_log FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND talent.is_member()
    AND CASE
      -- Who has which right on an account is for its holders.
      WHEN account_id IS NOT NULL THEN account_id IN (SELECT talent.accounts_at(2::smallint))
        AND (object <> 'access' OR account_id IN (SELECT talent.accounts_at(4::smallint)))
      ELSE owner_id IS NULL OR owner_id = nullif(current_setting('app.user_id', true), '')::uuid
    END);
-- A row takes the number that next_seq() gave to its own transaction: xmin says who took it, so nothing
-- joins a past action. (next_seq() inside a savepoint would not count.) What is left to a member with a
-- hand on the SQL: rows under their own name, dated now, in an action of their own, about things they
-- may edit. object, action, before and after are not checked against the books.
CREATE POLICY add ON talent.change_log FOR INSERT TO talent_app
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND talent.is_member()
    AND author = nullif(current_setting('app.user_id', true), '')::uuid
    AND EXISTS (SELECT FROM talent.space s WHERE s.id = change_log.space_id AND s.last_seq = change_log.seq
      AND s.xmin = pg_current_xact_id_if_assigned()::xid)
    AND CASE
      WHEN account_id IS NOT NULL THEN account_id IN (SELECT talent.accounts_at(3::smallint))
      ELSE owner_id IS NULL OR owner_id = nullif(current_setting('app.user_id', true), '')::uuid
    END);
