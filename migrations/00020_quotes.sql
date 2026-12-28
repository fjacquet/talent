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

-- A split that the source announces for a position, after its first movement: new units for old ones.
-- While no movement of the position says it, the screens do; dismissed, it is never said again.
CREATE TABLE talent.quote_split (
  space_id    uuid    NOT NULL REFERENCES talent.space,
  holding_id  uuid    NOT NULL,
  account_id  uuid    NOT NULL,
  day         date    NOT NULL CHECK (day BETWEEN '1900-01-01' AND '2200-12-31'),
  numerator   numeric NOT NULL CHECK (numerator > 0 AND numerator < 1e15 AND scale(trim_scale(numerator)) <= 18),
  denominator numeric NOT NULL CHECK (denominator > 0 AND denominator < 1e15 AND scale(trim_scale(denominator)) <= 18),
  dismissed   boolean NOT NULL DEFAULT false,
  PRIMARY KEY (space_id, holding_id, account_id, day),
  FOREIGN KEY (space_id, holding_id, account_id) REFERENCES talent.holding (space_id, id, account_id) ON DELETE CASCADE
);
GRANT SELECT, INSERT, DELETE ON talent.quote_split TO talent_app;
GRANT UPDATE (dismissed) ON talent.quote_split TO talent_app;
GRANT SELECT, INSERT, UPDATE ON talent.quote_split TO talent_policy;
ALTER TABLE talent.quote_split ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
CREATE POLICY read ON talent.quote_split FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint)));
CREATE POLICY add ON talent.quote_split FOR INSERT TO talent_app
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));
CREATE POLICY change ON talent.quote_split FOR UPDATE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));
CREATE POLICY remove ON talent.quote_split FOR DELETE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));

-- What was asked of the source, position by position, so that nothing one is quoted tells of who else
-- holds the symbol. Only the functions below read or write these two tables. A position is asked once a
-- day; after a refusal nothing is, until the next day. claim orders the turns by their time; reached is
-- the earliest day that an answer was had from.
CREATE TABLE talent.quote_asked (
  space_id   uuid NOT NULL REFERENCES talent.space,
  holding_id uuid NOT NULL,
  day        date NOT NULL,
  claim      uuid NOT NULL,
  since      date NOT NULL,
  reached    date,
  PRIMARY KEY (space_id, holding_id),
  FOREIGN KEY (space_id, holding_id) REFERENCES talent.holding ON DELETE CASCADE
);
CREATE TABLE talent.quote_stop (
  one boolean PRIMARY KEY DEFAULT true CHECK (one),
  day date    NOT NULL
);
ALTER TABLE talent.quote_asked ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.quote_stop  ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
GRANT SELECT, INSERT, UPDATE, DELETE ON talent.quote_asked, talent.quote_stop TO talent_policy;

-- Whether two days are within five working days of each other: a split that a broker books later than
-- the exchange did it is the same split.
-- +goose StatementBegin
CREATE FUNCTION talent.near_days(a date, b date) RETURNS boolean
LANGUAGE sql IMMUTABLE SET search_path = talent, pg_temp AS $$
  SELECT CASE WHEN abs(a - b) > 30 THEN false ELSE
    (SELECT count(*) FROM generate_series(1, abs(a - b)) g WHERE extract(isodow FROM least(a, b) + g) < 6) <= 5 END
$$;
-- +goose StatementEnd

-- Which split movement of a position answers to which announcement: of the same ratio and near in days,
-- the closest pairs first, one for one. counts is the day of the source, unless another movement of the
-- position lies between it and the day entered: the movements would then add up otherwise than they were
-- entered, so the entered day stays. The program reads it too: there is one rule for every figure.
-- +goose StatementBegin
CREATE FUNCTION talent.split_matches(p_space uuid, p_holding uuid)
  RETURNS TABLE (trade uuid, entered_day date, announced date, counts date)
LANGUAGE plpgsql STABLE SET search_path = talent, pg_temp AS $$
DECLARE
  e record;
  trades uuid[] := '{}';
  days date[] := '{}';
BEGIN
  FOR e IN SELECT t.id, t.day, s.day AS said FROM trade t
    JOIN quote_split s ON s.space_id = t.space_id AND s.holding_id = t.holding_id AND NOT s.dismissed
      AND near_days(s.day, t.day) AND t.quantity * s.denominator = s.numerator * t.per
    WHERE t.space_id = p_space AND t.holding_id = p_holding AND t.kind = 'split' AND NOT t.cancelled
    ORDER BY abs(s.day - t.day), s.day, t.day, t.entered, t.id
  LOOP
    CONTINUE WHEN e.id = ANY (trades) OR e.said = ANY (days);
    trades := trades || e.id;
    days := days || e.said;
    trade := e.id;
    entered_day := e.day;
    announced := e.said;
    counts := e.said;
    IF e.day <> e.said AND EXISTS (SELECT FROM trade o WHERE o.space_id = p_space AND o.holding_id = p_holding
      AND o.id <> e.id AND NOT o.cancelled AND o.day BETWEEN least(e.day, e.said) AND greatest(e.day, e.said)) THEN
      counts := e.day;
    END IF;
    RETURN NEXT;
  END LOOP;
END $$;
-- +goose StatementEnd

-- The day a split movement counts from in the values.
-- +goose StatementBegin
CREATE FUNCTION talent.split_day(p_space uuid, p_holding uuid, p_trade uuid, p_day date) RETURNS date
LANGUAGE sql STABLE SET search_path = talent, pg_temp AS $$
  SELECT coalesce((SELECT m.counts FROM split_matches(p_space, p_holding) m WHERE m.trade = p_trade), p_day)
$$;
-- +goose StatementEnd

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

-- The next position to ask the source for on p_day, marked as asked, so that two servers ask once; none
-- when every held one was, or after a refusal. The one asked longest ago comes first, so that a symbol
-- that the source always fails on keeps no other waiting. since is the day to ask from: that of the
-- first movement until an answer was had from there, else that of the last quote.
-- +goose StatementBegin
CREATE FUNCTION talent.quote_claim(p_day date) RETURNS TABLE (claim uuid, symbol text, since date)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
#variable_conflict use_column
BEGIN
  PERFORM pg_advisory_xact_lock(hashtextextended('talent:quotes', 0));
  IF EXISTS (SELECT FROM quote_stop s WHERE s.day >= p_day) THEN
    RETURN;
  END IF;
  RETURN QUERY
    WITH next AS (
      SELECT h.space_id, h.id, h.quote_symbol AS symbol,
        CASE WHEN a.reached IS NULL OR a.reached > f.first THEN f.first ELSE coalesce(q.last, f.first) END AS since
      FROM holding h
      JOIN space s ON s.id = h.space_id AND s.deleted_at IS NULL
      CROSS JOIN LATERAL (SELECT min(t.day) AS first FROM trade t
        WHERE t.space_id = h.space_id AND t.holding_id = h.id AND NOT t.cancelled) f
      LEFT JOIN quote_asked a ON a.space_id = h.space_id AND a.holding_id = h.id
      LEFT JOIN LATERAL (SELECT max(x.day) AS last FROM quote x
        WHERE x.space_id = h.space_id AND x.holding_id = h.id) q ON true
      WHERE h.quote_symbol <> '-' AND (a.day IS NULL OR a.day < p_day) AND quantity_held(h.space_id, h.id) <> 0
      ORDER BY a.claim NULLS FIRST, h.id
      LIMIT 1),
    marked AS (
      INSERT INTO quote_asked AS x (space_id, holding_id, day, claim, since)
      SELECT n.space_id, n.id, p_day, uuidv7(), n.since FROM next n
      ON CONFLICT (space_id, holding_id) DO UPDATE SET day = excluded.day, claim = excluded.claim, since = excluded.since
      RETURNING x.claim AS claim)
    SELECT m.claim, n.symbol, n.since FROM next n CROSS JOIN marked m;
END $$;
-- +goose StatementEnd

-- Writes an answer into the position that the claim marked, from its first movement on: its closes, unless
-- their currency is not that of those it has, and the splits announced after that movement.
-- +goose StatementBegin
CREATE FUNCTION talent.quote_store(p_claim uuid, p_currency text, p_days date[], p_prices numeric[],
  p_split_days date[], p_numerators numeric[], p_denominators numeric[]) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  h record;
  first date;
BEGIN
  SELECT o.space_id, o.id, o.account_id INTO h FROM quote_asked a
    JOIN holding o ON o.space_id = a.space_id AND o.id = a.holding_id AND o.quote_symbol <> '-'
    JOIN space s ON s.id = o.space_id AND s.deleted_at IS NULL
    WHERE a.claim = p_claim;
  IF NOT FOUND THEN
    RETURN;
  END IF;
  SELECT min(t.day) INTO first FROM trade t WHERE t.space_id = h.space_id AND t.holding_id = h.id AND NOT t.cancelled;
  IF EXISTS (SELECT FROM quote q WHERE q.space_id = h.space_id AND q.holding_id = h.id AND q.currency <> p_currency) THEN
    RETURN;
  END IF;
  INSERT INTO quote (space_id, holding_id, account_id, currency, day, price)
    SELECT h.space_id, h.id, h.account_id, p_currency, x.day, x.price FROM unnest(p_days, p_prices) x (day, price)
    WHERE x.day >= first
    ON CONFLICT (space_id, holding_id, account_id, day) DO UPDATE SET price = excluded.price;
  INSERT INTO quote_split (space_id, holding_id, account_id, day, numerator, denominator)
    SELECT h.space_id, h.id, h.account_id, x.day, x.n, x.d
    FROM unnest(p_split_days, p_numerators, p_denominators) x (day, n, d)
    WHERE x.day > first
    ON CONFLICT (space_id, holding_id, account_id, day) DO UPDATE SET numerator = excluded.numerator,
      denominator = excluded.denominator;
  UPDATE quote_asked SET reached = least(reached, since) WHERE claim = p_claim;
END $$;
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

-- A position whose listing was just chosen is asked again, today included; for who may edit it.
CREATE FUNCTION talent.quote_forget(p_holding uuid) RETURNS void
LANGUAGE sql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  DELETE FROM quote_asked a USING holding h
  WHERE a.space_id = nullif(current_setting('app.space_id', true), '')::uuid AND a.holding_id = p_holding
    AND h.space_id = a.space_id AND h.id = a.holding_id AND h.account_id IN (SELECT accounts_at(3::smallint))
$$;

REVOKE ALL ON FUNCTION talent.quantity_held(uuid, uuid), talent.near_days(date, date),
  talent.split_matches(uuid, uuid), talent.split_day(uuid, uuid, uuid, date),
  talent.quote_claim(date), talent.quote_store(uuid, text, date[], numeric[], date[], numeric[], numeric[]),
  talent.quote_refused(date), talent.quote_stopped(date), talent.quote_forget(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.quantity_held(uuid, uuid), talent.near_days(date, date),
  talent.split_matches(uuid, uuid), talent.split_day(uuid, uuid, uuid, date) TO talent_policy;
-- Run by the app under its own policies.
GRANT EXECUTE ON FUNCTION talent.near_days(date, date), talent.split_matches(uuid, uuid) TO talent_app;
GRANT EXECUTE ON FUNCTION talent.quote_claim(date), talent.quote_store(uuid, text, date[], numeric[], date[], numeric[], numeric[]),
  talent.quote_refused(date), talent.quote_stopped(date), talent.quote_forget(uuid) TO talent_app;
ALTER FUNCTION talent.quote_claim(date) OWNER TO talent_policy;
ALTER FUNCTION talent.quote_store(uuid, text, date[], numeric[], date[], numeric[], numeric[]) OWNER TO talent_policy;
ALTER FUNCTION talent.quote_refused(date) OWNER TO talent_policy;
ALTER FUNCTION talent.quote_stopped(date) OWNER TO talent_policy;
ALTER FUNCTION talent.quote_forget(uuid) OWNER TO talent_policy;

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
  SELECT h.pos, h.name, h.nature = 'crypto', h.currency,
    CASE WHEN t.kind = 'split' THEN split_day(h.space_id, h.id, t.id, t.day) ELSE t.day END, t.entered, t.id, t.kind,
    t.quantity, t.per, t.amount, NULL::numeric, NULL::text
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
        SELECT c.day, CASE WHEN t.kind = 'split' THEN 0 WHEN t.kind IN ('sell', 'out', 'fee') THEN 2 ELSE 1 END AS rank,
          t.entered, t.id, t.kind, t.quantity, t.per, t.amount, NULL::text AS unit FROM trade t
          CROSS JOIN LATERAL (SELECT CASE WHEN t.kind = 'split' THEN split_day(sid, h.id, t.id, t.day) ELSE t.day END AS day) c
          WHERE t.space_id = sid AND t.holding_id = h.id AND NOT t.cancelled AND c.day <= upto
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
