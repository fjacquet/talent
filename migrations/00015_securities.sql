-- +goose Up

-- Securities and crypto. An account of this type keeps money like any other; its positions are computed
-- from their movements, and no quantity, cost or value is stored.
ALTER TABLE talent.account DROP CONSTRAINT account_type_check,
  ADD CONSTRAINT account_type_check CHECK (type IN ('current', 'savings', 'cash', 'card', 'asset', 'invest'));
ALTER TABLE talent.split DROP CONSTRAINT split_kind_check,
  ADD CONSTRAINT split_kind_check CHECK (kind IN ('category', 'transfer', 'adjustment', 'trade'));
ALTER TABLE talent.operation ADD CONSTRAINT operation_on_account UNIQUE (space_id, id, account_id);

-- A position belongs to one account: the same security on two accounts is two of them, and the rights
-- are those of the account. account_id and currency repeat into what hangs on it, so that a policy needs
-- no join and a guess about a hidden pair fails like any other.
CREATE TABLE talent.holding (
  space_id   uuid NOT NULL REFERENCES talent.space,
  id         uuid NOT NULL,
  account_id uuid NOT NULL,
  name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
  symbol     text NOT NULL CHECK (char_length(symbol) BETWEEN 1 AND 40),
  isin       text CHECK (isin ~ '^[A-Z]{2}[A-Z0-9]{9}[0-9]$'),
  nature     text NOT NULL CHECK (nature IN ('security', 'crypto')),
  currency   text NOT NULL REFERENCES talent.currency,
  PRIMARY KEY (space_id, id),
  UNIQUE (space_id, id, account_id, currency),
  FOREIGN KEY (space_id, account_id) REFERENCES talent.account ON DELETE CASCADE
);
CREATE INDEX ON talent.holding (space_id, account_id);

-- One movement. quantity is what is bought, sold, received or given; for a split, per old units become
-- quantity new ones. amount and fee are in the currency of the holding, the amount of a buy or a sale
-- before its fee. The money of a buy, a sale or a dividend is the operation; a swap of one holding for
-- another is a sale and a buy that share swap_id and have none. No action on the holding: an account with
-- movements is not deleted.
CREATE TABLE talent.trade (
  space_id     uuid        NOT NULL REFERENCES talent.space,
  id           uuid        NOT NULL,
  holding_id   uuid        NOT NULL,
  account_id   uuid        NOT NULL,
  currency     text        NOT NULL,
  day          date        NOT NULL CHECK (day BETWEEN '1900-01-01' AND '2200-12-31'),
  kind         text        NOT NULL CHECK (kind IN ('buy', 'sell', 'dividend', 'split', 'in', 'out', 'reward', 'fee')),
  quantity     numeric     NOT NULL CHECK (quantity >= 0 AND quantity < 1e15 AND scale(trim_scale(quantity)) <= 18),
  per          numeric     NOT NULL DEFAULT 1 CHECK (per > 0 AND per < 1e15 AND scale(trim_scale(per)) <= 18),
  amount       numeric     NOT NULL DEFAULT 0 CHECK (amount >= 0 AND amount < 1e15),
  fee          numeric     NOT NULL DEFAULT 0 CHECK (fee >= 0 AND fee < 1e15),
  operation_id uuid,
  swap_id      uuid,
  cancelled    boolean     NOT NULL DEFAULT false,
  version      integer     NOT NULL DEFAULT 1,
  -- The order of entry, for the movements of one day.
  entered      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (space_id, id),
  UNIQUE (space_id, operation_id, account_id),
  FOREIGN KEY (space_id, holding_id, account_id, currency) REFERENCES talent.holding (space_id, id, account_id, currency),
  -- Checked at the end: a movement and its operation are written and removed together.
  FOREIGN KEY (space_id, operation_id, account_id) REFERENCES talent.operation (space_id, id, account_id)
    DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX ON talent.trade (space_id, account_id);
CREATE INDEX ON talent.trade (space_id, holding_id);

-- The price of one unit on a day, given by hand or by a file. That of a buy or a sale is computed from it.
CREATE TABLE talent.price (
  space_id   uuid    NOT NULL REFERENCES talent.space,
  holding_id uuid    NOT NULL,
  account_id uuid    NOT NULL,
  currency   text    NOT NULL,
  day        date    NOT NULL CHECK (day BETWEEN '1900-01-01' AND '2200-12-31'),
  price      numeric NOT NULL CHECK (price > 0 AND price < 1e15 AND scale(trim_scale(price)) <= 12),
  source     text    NOT NULL CHECK (source IN ('manual', 'file')),
  PRIMARY KEY (space_id, holding_id, account_id, day),
  FOREIGN KEY (space_id, holding_id, account_id, currency) REFERENCES talent.holding (space_id, id, account_id, currency)
    ON DELETE CASCADE
);

GRANT SELECT, INSERT, DELETE ON talent.holding, talent.trade, talent.price TO talent_app;
GRANT UPDATE (name, symbol, isin) ON talent.holding TO talent_app;
GRANT UPDATE (day, quantity, per, amount, fee, cancelled, version) ON talent.trade TO talent_app;
GRANT UPDATE (price, source) ON talent.price TO talent_app;
GRANT SELECT, DELETE ON talent.holding, talent.trade, talent.price TO talent_policy;

ALTER TABLE talent.holding ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.trade   ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.price   ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;

CREATE POLICY read ON talent.holding FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint)));
CREATE POLICY add ON talent.holding FOR INSERT TO talent_app
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));
CREATE POLICY change ON talent.holding FOR UPDATE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));
CREATE POLICY remove ON talent.holding FOR DELETE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));

CREATE POLICY read ON talent.trade FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint)));
CREATE POLICY add ON talent.trade FOR INSERT TO talent_app
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));
CREATE POLICY change ON talent.trade FOR UPDATE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));
CREATE POLICY remove ON talent.trade FOR DELETE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));

CREATE POLICY read ON talent.price FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint)));
CREATE POLICY add ON talent.price FOR INSERT TO talent_app
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));
CREATE POLICY change ON talent.price FOR UPDATE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));
CREATE POLICY remove ON talent.price FOR DELETE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));

-- What the values of an account are computed from, for who reads it, in one statement. Cancelled movements
-- count for nothing; a row without a kind is a price.
-- +goose StatementBegin
CREATE FUNCTION talent.valuation_facts(acc uuid) RETURNS TABLE (pos bigint, name text, crypto boolean,
  currency text, day date, entered timestamptz, trade uuid, kind text, quantity numeric, per numeric, amount numeric,
  price numeric)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  WITH h AS (SELECT row_number() OVER (ORDER BY h.name, h.id) AS pos, h.* FROM holding h
    WHERE h.space_id = nullif(current_setting('app.space_id', true), '')::uuid AND h.account_id = acc
      AND acc IN (SELECT accounts_at(2::smallint)))
  SELECT h.pos, h.name, h.nature = 'crypto', h.currency, t.day, t.entered, t.id, t.kind, t.quantity, t.per, t.amount,
    NULL::numeric
  FROM h JOIN trade t ON t.space_id = h.space_id AND t.holding_id = h.id AND NOT t.cancelled
  UNION ALL
  SELECT h.pos, h.name, h.nature = 'crypto', h.currency, p.day, NULL, NULL, NULL, NULL, NULL, NULL, p.price
  FROM h JOIN price p ON p.space_id = h.space_id AND p.holding_id = h.id
$$;
-- +goose StatementEnd

-- numerator / denominator rounded half away from zero to places decimals, exactly, as the program rounds
-- a price. Both are zero or more, the denominator more.
-- +goose StatementBegin
CREATE FUNCTION talent.ratio(numerator numeric, denominator numeric, places int) RETURNS numeric
LANGUAGE sql IMMUTABLE SET search_path = talent, pg_temp AS $$
  SELECT div(2 * numerator * ('1e' || places)::numeric + denominator, 2 * denominator) * ('1e-' || places)::numeric
$$;
-- +goose StatementEnd

-- What the positions of an account are worth at the end of upto, per currency and nothing else, for who
-- sees at least its balance. It adds up as internal/invest does, which a test compares: a row with
-- unpriced says that the currency has a position without a price.
-- +goose StatementBegin
CREATE FUNCTION talent.positions_worth(acc uuid, upto date) RETURNS TABLE (currency text, value numeric, unpriced boolean)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
#variable_conflict use_column
DECLARE
  sid uuid := nullif(current_setting('app.space_id', true), '')::uuid;
  h record; e record; q numeric; p numeric; v numeric; n numeric; moved boolean; sums jsonb := '{}'; lacks text[] := '{}';
BEGIN
  IF acc NOT IN (SELECT accounts_at(1::smallint)) THEN RETURN; END IF;
  FOR h IN SELECT o.id, o.currency, c.decimals FROM holding o JOIN currency c ON c.code = o.currency
    WHERE o.space_id = sid AND o.account_id = acc
  LOOP
    q := 0; p := NULL; moved := false;
    -- In the order of the program: a split, what comes in, what goes out, then the price given for the day.
    FOR e IN SELECT * FROM (
        SELECT t.day, CASE WHEN t.kind = 'split' THEN 0 WHEN t.kind IN ('sell', 'out', 'fee') THEN 2 ELSE 1 END AS rank,
          t.entered, t.id, t.kind, t.quantity, t.per, t.amount FROM trade t
          WHERE t.space_id = sid AND t.holding_id = h.id AND NOT t.cancelled AND t.day <= upto
        UNION ALL SELECT r.day, 3, NULL, NULL, 'price', r.price, NULL, NULL FROM price r
          WHERE r.space_id = sid AND r.holding_id = h.id AND r.day <= upto) x
      ORDER BY x.day, x.rank, x.entered, x.id
    LOOP
      moved := moved OR e.kind <> 'price';
      IF e.kind = 'price' THEN
        p := e.quantity;
      ELSIF e.kind = 'split' THEN
        -- Cut toward zero at 18 decimals.
        q := div(q * e.quantity * 1e18, e.per) * 1e-18;
        p := ratio(p * e.per, e.quantity, 12);
      ELSIF e.kind IN ('buy', 'in', 'reward') THEN
        q := q + e.quantity;
      ELSIF e.kind IN ('sell', 'out', 'fee') THEN
        q := q - e.quantity;
      END IF;
      IF e.kind IN ('buy', 'sell') AND ratio(e.amount, e.quantity, 12) > 0 THEN
        p := ratio(e.amount, e.quantity, 12);
      END IF;
    END LOOP;
    CONTINUE WHEN NOT moved;
    IF q <> 0 AND coalesce(p, 0) = 0 THEN
      lacks := lacks || h.currency;
      CONTINUE;
    END IF;
    -- Half to even, to the decimals of the currency.
    v := q * coalesce(p, 0) * ('1e' || h.decimals)::numeric;
    n := floor(v);
    IF v - n > 0.5 OR (v - n = 0.5 AND mod(n, 2) = 1) THEN n := n + 1; END IF;
    sums := jsonb_set(sums, ARRAY[h.currency],
      to_jsonb(coalesce((sums ->> h.currency)::numeric, 0) + n * ('1e-' || h.decimals)::numeric));
  END LOOP;
  RETURN QUERY SELECT k, v::numeric, false FROM jsonb_each_text(sums) s(k, v)
    UNION ALL SELECT DISTINCT l, NULL::numeric, true FROM unnest(lacks) l;
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION talent.ratio(numeric, numeric, int), talent.positions_worth(uuid, date) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.ratio(numeric, numeric, int) TO talent_policy;
GRANT EXECUTE ON FUNCTION talent.positions_worth(uuid, date) TO talent_app;
ALTER FUNCTION talent.positions_worth(uuid, date) OWNER TO talent_policy;
REVOKE ALL ON FUNCTION talent.valuation_facts(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.valuation_facts(uuid) TO talent_app;
ALTER FUNCTION talent.valuation_facts(uuid) OWNER TO talent_policy;

-- last_undoable of 00012 with one change: an action on a movement is taken back like one on an
-- operation, a split or a swap included, which write no operation.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION talent.last_undoable(p_before bigint) RETURNS bigint
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := nullif(current_setting('app.space_id', true), '')::uuid;
  uid uuid := nullif(current_setting('app.user_id', true), '')::uuid;
  n bigint;
BEGIN
  IF NOT is_member() THEN
    RETURN NULL;
  END IF;
  FOR n IN SELECT DISTINCT c.seq FROM change_log c
    WHERE c.space_id = sid AND c.author = uid AND (c.object IN ('operation', 'trade') OR c.action = 'merge') AND c.undoes IS NULL
      AND (p_before IS NULL OR c.seq < p_before)
    ORDER BY c.seq DESC
  LOOP
    IF NOT EXISTS (SELECT FROM change_log u WHERE u.space_id = sid AND u.undoes = n AND u.author = uid)
      AND NOT EXISTS (SELECT FROM change_log x
        WHERE x.space_id = sid AND x.seq = n AND x.account_id NOT IN (SELECT accounts_at(3::smallint)))
      AND NOT EXISTS (SELECT FROM change_log x
        CROSS JOIN LATERAL (SELECT l.account_id, l.after FROM change_log l
          WHERE l.space_id = x.space_id AND l.object = 'operation' AND l.object_id = x.object_id
          ORDER BY l.seq DESC, l.after IS NULL LIMIT 1) latest
        WHERE x.space_id = sid AND x.seq = n AND x.author = uid AND x.object = 'operation' AND latest.after IS NULL
          AND NOT EXISTS (SELECT FROM account a WHERE a.space_id = sid AND a.id = latest.account_id))
      AND NOT EXISTS (SELECT FROM change_log x
        JOIN change_log l ON l.space_id = x.space_id AND l.object = 'operation' AND l.object_id = x.object_id
          AND l.seq >= x.seq AND l.undoes IS NULL
        CROSS JOIN LATERAL jsonb_array_elements(l.before -> 'splits') line
        WHERE x.space_id = sid AND x.seq = n AND x.author = uid AND x.object = 'operation'
          AND line ->> 'category_id' IS NOT NULL
          AND NOT EXISTS (SELECT FROM category g WHERE g.space_id = sid AND g.id = (line ->> 'category_id')::uuid)
          AND NOT EXISTS (SELECT FROM change_log u
            WHERE u.space_id = l.space_id AND u.undoes = l.seq AND u.author = l.author))
    THEN
      RETURN n;
    END IF;
  END LOOP;
  RETURN NULL;
END $$;
-- +goose StatementEnd

-- Erasing a family takes its positions too: purge_space of 00014 with three lines more.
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
  DELETE FROM price           WHERE space_id = sid;
  DELETE FROM trade           WHERE space_id = sid;
  DELETE FROM holding         WHERE space_id = sid;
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
