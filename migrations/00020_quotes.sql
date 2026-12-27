-- +goose Up

-- Automatic quotes. The symbol of the source is kept per position: none until it is confirmed, '-' for
-- "no quotes for this one".
ALTER TABLE talent.holding
  ADD COLUMN quote_symbol text CHECK (quote_symbol ~ '^(-|[A-Z0-9^][A-Z0-9.=^-]{0,30})$'),
  ADD CONSTRAINT holding_on_account UNIQUE (space_id, id, account_id);
GRANT UPDATE (quote_symbol) ON talent.holding TO talent_app;

-- The price of one unit on a day as the source gave it, in the currency of its listing, which may not be
-- that of the holding. A price given by hand or by a file for that day replaces it. No time of writing
-- is kept: it would tell of others.
CREATE TABLE talent.quote (
  space_id   uuid    NOT NULL REFERENCES talent.space,
  holding_id uuid    NOT NULL,
  account_id uuid    NOT NULL,
  currency   text    NOT NULL REFERENCES talent.currency,
  day        date    NOT NULL CHECK (day BETWEEN '1900-01-01' AND '2200-12-31'),
  price      numeric NOT NULL CHECK (price > 0 AND price < 1e15 AND scale(trim_scale(price)) <= 12),
  PRIMARY KEY (space_id, holding_id, account_id, day),
  -- The cascade is how a family that is erased, and a position that is removed, take their quotes.
  FOREIGN KEY (space_id, holding_id, account_id) REFERENCES talent.holding (space_id, id, account_id) ON DELETE CASCADE
);

-- Those of a restored export are written as they were; the server writes the others through quote_store.
GRANT SELECT, INSERT, DELETE ON talent.quote TO talent_app;
GRANT SELECT, INSERT, UPDATE ON talent.quote TO talent_policy;
ALTER TABLE talent.quote ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
CREATE POLICY read ON talent.quote FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint)));
CREATE POLICY add ON talent.quote FOR INSERT TO talent_app
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));
CREATE POLICY remove ON talent.quote FOR DELETE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));

-- What was asked of the source, for the whole server: it belongs to no family, and only the functions
-- below read or write it. A symbol is asked once a day; after a refusal nothing is, until the next day.
CREATE TABLE talent.quote_asked (
  symbol text PRIMARY KEY,
  day    date NOT NULL
);
CREATE TABLE talent.quote_stop (
  one boolean PRIMARY KEY DEFAULT true CHECK (one),
  day date    NOT NULL
);
ALTER TABLE talent.quote_asked ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.quote_stop  ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
GRANT SELECT, INSERT, UPDATE, DELETE ON talent.quote_asked, talent.quote_stop TO talent_policy;

-- The units held in one position, added up as internal/invest does.
-- +goose StatementBegin
CREATE FUNCTION talent.quantity_held(p_space uuid, p_holding uuid) RETURNS numeric
LANGUAGE plpgsql STABLE SET search_path = talent, pg_temp AS $$
DECLARE
  e record;
  q numeric := 0;
BEGIN
  FOR e IN SELECT t.kind, t.quantity, t.per FROM trade t
    WHERE t.space_id = p_space AND t.holding_id = p_holding AND NOT t.cancelled
    ORDER BY t.day, CASE WHEN t.kind = 'split' THEN 0 WHEN t.kind IN ('sell', 'out', 'fee') THEN 2 ELSE 1 END, t.entered, t.id
  LOOP
    IF e.kind = 'split' THEN
      q := div(q * e.quantity * 1e18, e.per) * 1e-18;
    ELSIF e.kind IN ('buy', 'in', 'reward') THEN
      q := q + e.quantity;
    ELSIF e.kind IN ('sell', 'out', 'fee') THEN
      q := q - e.quantity;
    END IF;
  END LOOP;
  RETURN q;
END $$;
-- +goose StatementEnd

-- The next symbol to ask the source on p_day, marked as asked, so that two servers ask once; none when
-- every held one was, or after a refusal. since is the day to ask from: that of the first movement where
-- the quotes do not reach back to it, else that of the last one.
-- +goose StatementBegin
CREATE FUNCTION talent.quote_claim(p_day date) RETURNS TABLE (symbol text, since date)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
#variable_conflict use_column
BEGIN
  PERFORM pg_advisory_xact_lock(hashtextextended('talent:quotes', 0));
  IF EXISTS (SELECT FROM quote_stop s WHERE s.day >= p_day) THEN
    RETURN;
  END IF;
  RETURN QUERY
    WITH held AS (
      SELECT h.quote_symbol AS symbol,
        (SELECT min(t.day) FROM trade t WHERE t.space_id = h.space_id AND t.holding_id = h.id AND NOT t.cancelled) AS first,
        q.first AS quoted_first, q.last AS quoted_last
      FROM holding h
      JOIN space s ON s.id = h.space_id AND s.deleted_at IS NULL
      LEFT JOIN LATERAL (SELECT min(x.day) AS first, max(x.day) AS last FROM quote x
        WHERE x.space_id = h.space_id AND x.holding_id = h.id) q ON true
      WHERE h.quote_symbol <> '-'
        AND NOT EXISTS (SELECT FROM quote_asked a WHERE a.symbol = h.quote_symbol AND a.day >= p_day)
        AND quantity_held(h.space_id, h.id) <> 0),
    next AS (
      SELECT x.symbol, min(CASE WHEN x.quoted_first IS NULL OR x.quoted_first > x.first + 10 THEN x.first
        ELSE x.quoted_last END) AS since
      FROM held x GROUP BY x.symbol ORDER BY x.symbol LIMIT 1),
    marked AS (
      INSERT INTO quote_asked AS a (symbol, day) SELECT n.symbol, p_day FROM next n
      ON CONFLICT (symbol) DO UPDATE SET day = excluded.day)
    SELECT n.symbol, n.since FROM next n;
END $$;
-- +goose StatementEnd

-- Writes the closes of a symbol into every position that holds it, from its first movement on.
-- +goose StatementBegin
CREATE FUNCTION talent.quote_store(p_symbol text, p_currency text, p_days date[], p_prices numeric[]) RETURNS void
LANGUAGE sql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  INSERT INTO quote (space_id, holding_id, account_id, currency, day, price)
  SELECT h.space_id, h.id, h.account_id, p_currency, x.day, x.price
  FROM holding h
  JOIN space s ON s.id = h.space_id AND s.deleted_at IS NULL
  CROSS JOIN LATERAL (SELECT min(t.day) AS first FROM trade t
    WHERE t.space_id = h.space_id AND t.holding_id = h.id AND NOT t.cancelled) f
  JOIN unnest(p_days, p_prices) x (day, price) ON x.day >= f.first
  WHERE h.quote_symbol = p_symbol AND p_symbol <> '-' AND quantity_held(h.space_id, h.id) <> 0
  ON CONFLICT (space_id, holding_id, account_id, day) DO UPDATE SET currency = excluded.currency, price = excluded.price
$$;
-- +goose StatementEnd

-- A refusal of the source: nothing more is asked on p_day.
CREATE FUNCTION talent.quote_refused(p_day date) RETURNS void
LANGUAGE sql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  INSERT INTO quote_stop (day) VALUES (p_day) ON CONFLICT (one) DO UPDATE SET day = excluded.day
$$;

CREATE FUNCTION talent.quote_stopped(p_day date) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  SELECT EXISTS (SELECT FROM quote_stop WHERE day >= p_day)
$$;

-- A symbol that somebody has just confirmed is asked even if it was today: whether it was would tell
-- that another holds it.
CREATE FUNCTION talent.quote_forget(p_symbol text) RETURNS void
LANGUAGE sql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  DELETE FROM quote_asked WHERE symbol = p_symbol
$$;

REVOKE ALL ON FUNCTION talent.quantity_held(uuid, uuid), talent.quote_claim(date),
  talent.quote_store(text, text, date[], numeric[]), talent.quote_refused(date), talent.quote_stopped(date),
  talent.quote_forget(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.quantity_held(uuid, uuid) TO talent_policy;
GRANT EXECUTE ON FUNCTION talent.quote_claim(date), talent.quote_store(text, text, date[], numeric[]),
  talent.quote_refused(date), talent.quote_stopped(date), talent.quote_forget(text) TO talent_app;
ALTER FUNCTION talent.quote_claim(date) OWNER TO talent_policy;
ALTER FUNCTION talent.quote_store(text, text, date[], numeric[]) OWNER TO talent_policy;
ALTER FUNCTION talent.quote_refused(date) OWNER TO talent_policy;
ALTER FUNCTION talent.quote_stopped(date) OWNER TO talent_policy;
ALTER FUNCTION talent.quote_forget(text) OWNER TO talent_policy;

-- The values of 00015, with the quotes: a price now has its own currency, unit, and a quote counts only
-- on a day without a price given by hand or by a file.
DROP FUNCTION talent.valuation_facts(uuid);
-- +goose StatementBegin
CREATE FUNCTION talent.valuation_facts(acc uuid) RETURNS TABLE (pos bigint, name text, crypto boolean,
  currency text, day date, entered timestamptz, trade uuid, kind text, quantity numeric, per numeric, amount numeric,
  price numeric, unit text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  WITH h AS (SELECT row_number() OVER (ORDER BY h.name, h.id) AS pos, h.* FROM holding h
    WHERE h.space_id = nullif(current_setting('app.space_id', true), '')::uuid AND h.account_id = acc
      AND acc IN (SELECT accounts_at(2::smallint)))
  SELECT h.pos, h.name, h.nature = 'crypto', h.currency, t.day, t.entered, t.id, t.kind, t.quantity, t.per, t.amount,
    NULL::numeric, NULL::text
  FROM h JOIN trade t ON t.space_id = h.space_id AND t.holding_id = h.id AND NOT t.cancelled
  UNION ALL
  SELECT h.pos, h.name, h.nature = 'crypto', h.currency, p.day, NULL, NULL, NULL, NULL, NULL, NULL, p.price, h.currency
  FROM h JOIN price p ON p.space_id = h.space_id AND p.holding_id = h.id
  UNION ALL
  SELECT h.pos, h.name, h.nature = 'crypto', h.currency, q.day, NULL, NULL, NULL, NULL, NULL, NULL, q.price, q.currency
  FROM h JOIN quote q ON q.space_id = h.space_id AND q.holding_id = h.id
  WHERE NOT EXISTS (SELECT FROM price p WHERE p.space_id = q.space_id AND p.holding_id = q.holding_id AND p.day = q.day)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION talent.valuation_facts(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.valuation_facts(uuid) TO talent_app;
ALTER FUNCTION talent.valuation_facts(uuid) OWNER TO talent_policy;

-- positions_worth of 00015 with the quotes: the value of a position is in the currency of its last price.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION talent.positions_worth(acc uuid, upto date) RETURNS TABLE (currency text, value numeric, unpriced boolean)
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
#variable_conflict use_column
DECLARE
  sid uuid := nullif(current_setting('app.space_id', true), '')::uuid;
  h record; e record; q numeric; p numeric; v numeric; n numeric; d int; u text; moved boolean; sums jsonb := '{}';
  lacks text[] := '{}';
BEGIN
  IF acc NOT IN (SELECT accounts_at(1::smallint)) THEN RETURN; END IF;
  FOR h IN SELECT o.id, o.currency FROM holding o WHERE o.space_id = sid AND o.account_id = acc
  LOOP
    q := 0; p := NULL; u := h.currency; moved := false;
    -- In the order of the program: a split, what comes in, what goes out, then the price of the day.
    FOR e IN SELECT * FROM (
        SELECT t.day, CASE WHEN t.kind = 'split' THEN 0 WHEN t.kind IN ('sell', 'out', 'fee') THEN 2 ELSE 1 END AS rank,
          t.entered, t.id, t.kind, t.quantity, t.per, t.amount, NULL::text AS unit FROM trade t
          WHERE t.space_id = sid AND t.holding_id = h.id AND NOT t.cancelled AND t.day <= upto
        UNION ALL SELECT r.day, 3, NULL, NULL, 'price', r.price, NULL, NULL, h.currency FROM price r
          WHERE r.space_id = sid AND r.holding_id = h.id AND r.day <= upto
        UNION ALL SELECT r.day, 3, NULL, NULL, 'price', r.price, NULL, NULL, r.currency FROM quote r
          WHERE r.space_id = sid AND r.holding_id = h.id AND r.day <= upto AND NOT EXISTS (SELECT FROM price x
            WHERE x.space_id = sid AND x.holding_id = h.id AND x.day = r.day)) x
      ORDER BY x.day, x.rank, x.entered, x.id
    LOOP
      moved := moved OR e.kind <> 'price';
      IF e.kind = 'price' THEN
        p := e.quantity; u := e.unit;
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
        p := ratio(e.amount, e.quantity, 12); u := h.currency;
      END IF;
    END LOOP;
    CONTINUE WHEN NOT moved;
    IF q <> 0 AND coalesce(p, 0) = 0 THEN
      lacks := lacks || h.currency;
      CONTINUE;
    END IF;
    IF q = 0 THEN u := h.currency; END IF;
    SELECT c.decimals INTO d FROM currency c WHERE c.code = u;
    -- Half to even, to the decimals of the currency.
    v := q * coalesce(p, 0) * ('1e' || d)::numeric;
    n := floor(v);
    IF v - n > 0.5 OR (v - n = 0.5 AND mod(n, 2) = 1) THEN n := n + 1; END IF;
    sums := jsonb_set(sums, ARRAY[u], to_jsonb(coalesce((sums ->> u)::numeric, 0) + n * ('1e-' || d)::numeric));
  END LOOP;
  RETURN QUERY SELECT k, v::numeric, false FROM jsonb_each_text(sums) s(k, v)
    UNION ALL SELECT DISTINCT l, NULL::numeric, true FROM unnest(lacks) l;
END $$;
-- +goose StatementEnd
