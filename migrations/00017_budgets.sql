-- +goose Up

-- Budgets and savings goals (lot 2C). What is spent is never stored: it is computed on reading from the
-- category lines. A budget is seen by its owner and those it is shared with, while they read all its
-- accounts; a goal by its owner, while they read its account.

-- A line out of reports and budgets, or counted in the period before or after (OPE-10).
ALTER TABLE talent.split
  ADD COLUMN excluded boolean NOT NULL DEFAULT false,
  ADD COLUMN budget_shift smallint NOT NULL DEFAULT 0 CHECK (budget_shift BETWEEN -1 AND 1),
  ADD CONSTRAINT split_budget_kind CHECK (kind = 'category' OR (NOT excluded AND budget_shift = 0));
GRANT UPDATE (excluded, budget_shift) ON talent.split TO talent_app;

CREATE TABLE talent.budget (
  space_id uuid NOT NULL REFERENCES talent.space,
  id       uuid NOT NULL,
  owner_id uuid NOT NULL,
  name     text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
  currency text NOT NULL REFERENCES talent.currency,
  PRIMARY KEY (space_id, id),
  -- A member who leaves takes their budgets with them.
  FOREIGN KEY (space_id, owner_id) REFERENCES talent.membership ON DELETE CASCADE
);

-- No key on the currency: a refused change of an account would tell of a budget out of sight. An account
-- of another currency counts for nothing.
CREATE TABLE talent.budget_account (
  space_id   uuid NOT NULL,
  budget_id  uuid NOT NULL,
  account_id uuid NOT NULL,
  PRIMARY KEY (space_id, budget_id, account_id),
  FOREIGN KEY (space_id, budget_id) REFERENCES talent.budget ON DELETE CASCADE,
  FOREIGN KEY (space_id, account_id) REFERENCES talent.account ON DELETE CASCADE
);
CREATE INDEX ON talent.budget_account (space_id, account_id);

CREATE TABLE talent.budget_share (
  space_id  uuid NOT NULL,
  budget_id uuid NOT NULL,
  user_id   uuid NOT NULL,
  PRIMARY KEY (space_id, budget_id, user_id),
  FOREIGN KEY (space_id, budget_id) REFERENCES talent.budget ON DELETE CASCADE,
  FOREIGN KEY (space_id, user_id) REFERENCES talent.membership ON DELETE CASCADE
);
CREATE INDEX ON talent.budget_share (space_id, user_id);

-- Without a category, the line of the others.
CREATE TABLE talent.budget_line (
  space_id    uuid     NOT NULL,
  id          uuid     NOT NULL,
  budget_id   uuid     NOT NULL,
  category_id uuid,
  side        text     NOT NULL CHECK (side IN ('spent', 'received')),
  every       smallint NOT NULL CHECK (every BETWEEN 1 AND 120),
  unit        text     NOT NULL CHECK (unit IN ('week', 'month', 'year')),
  starts      date     NOT NULL CHECK (starts BETWEEN '1900-01-01' AND '2200-12-31'),
  ends        date     CHECK (ends BETWEEN starts AND '2200-12-31'),
  carry       boolean  NOT NULL DEFAULT false,
  PRIMARY KEY (space_id, id),
  FOREIGN KEY (space_id, budget_id) REFERENCES talent.budget ON DELETE CASCADE,
  FOREIGN KEY (space_id, category_id) REFERENCES talent.category,
  CONSTRAINT budget_line_one UNIQUE NULLS NOT DISTINCT (space_id, budget_id, category_id, side)
);
CREATE INDEX ON talent.budget_line (space_id, category_id);

-- The amount of each period from the one that starts on from_on.
CREATE TABLE talent.budget_amount (
  space_id uuid    NOT NULL,
  line_id  uuid    NOT NULL,
  from_on  date    NOT NULL,
  amount   numeric NOT NULL CHECK (amount >= 0 AND amount < 1e15),
  PRIMARY KEY (space_id, line_id, from_on),
  FOREIGN KEY (space_id, line_id) REFERENCES talent.budget_line ON DELETE CASCADE
);

CREATE TABLE talent.goal (
  space_id   uuid    NOT NULL,
  id         uuid    NOT NULL,
  owner_id   uuid    NOT NULL,
  account_id uuid    NOT NULL,
  currency   text    NOT NULL REFERENCES talent.currency,
  name       text    NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
  target     numeric NOT NULL CHECK (target > 0 AND target < 1e15),
  due        date    CHECK (due BETWEEN '1900-01-01' AND '2200-12-31'),
  PRIMARY KEY (space_id, id),
  FOREIGN KEY (space_id, owner_id) REFERENCES talent.membership ON DELETE CASCADE,
  FOREIGN KEY (space_id, account_id) REFERENCES talent.account ON DELETE CASCADE
);

-- The budgets the caller sees: theirs or shared with them, and every account of which they read. A
-- restore writes those of others, holding every account.
-- +goose StatementBegin
CREATE FUNCTION talent.budgets_seen() RETURNS SETOF uuid
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  SELECT b.id FROM budget b
  WHERE b.space_id = nullif(current_setting('app.space_id', true), '')::uuid AND is_member()
    AND (b.owner_id = nullif(current_setting('app.user_id', true), '')::uuid OR is_restoring(b.space_id)
      OR EXISTS (SELECT FROM budget_share s WHERE s.space_id = b.space_id AND s.budget_id = b.id
          AND s.user_id = nullif(current_setting('app.user_id', true), '')::uuid)
        AND EXISTS (SELECT FROM budget_account a WHERE a.space_id = b.space_id AND a.budget_id = b.id))
    AND NOT EXISTS (SELECT FROM budget_account a WHERE a.space_id = b.space_id AND a.budget_id = b.id
      AND a.account_id NOT IN (SELECT accounts_at(2::smallint)))
$$;
-- +goose StatementEnd

-- Whether the budget is shared with the caller, for the Go check: a member cannot read budget_share.
-- +goose StatementBegin
CREATE FUNCTION talent.budget_shared_with_me(p_budget uuid) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  SELECT is_member() AND EXISTS (SELECT FROM budget_share
    WHERE space_id = nullif(current_setting('app.space_id', true), '')::uuid AND budget_id = p_budget
      AND user_id = nullif(current_setting('app.user_id', true), '')::uuid)
$$;
-- +goose StatementEnd

-- The lines of budgets, those out of sight included, go from one category to another; to none, they are
-- removed. Where the budget has a line for the target already, the amounts add up if the periods are
-- the same, else that of the target stays. It answers what return_budget_lines needs.
-- +goose StatementBegin
CREATE FUNCTION talent.move_budget_lines(p_from uuid, p_into uuid) RETURNS jsonb
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := nullif(current_setting('app.space_id', true), '')::uuid;
  l budget_line;
  t budget_line;
  moved uuid[] := '{}';
  dropped jsonb := '[]';
  was jsonb;
  now_ jsonb;
BEGIN
  IF NOT is_member() THEN
    RETURN NULL;
  END IF;
  FOR l IN SELECT * FROM budget_line WHERE space_id = sid AND category_id = p_from ORDER BY id FOR UPDATE LOOP
    SELECT * INTO t FROM budget_line WHERE space_id = sid AND budget_id = l.budget_id AND category_id = p_into AND side = l.side;
    IF p_into IS NOT NULL AND t.id IS NULL THEN
      UPDATE budget_line SET category_id = p_into WHERE space_id = sid AND id = l.id;
      moved := moved || l.id;
      CONTINUE;
    END IF;
    was := NULL;
    now_ := NULL;
    IF (l.every, l.unit, l.starts, l.ends) IS NOT DISTINCT FROM (t.every, t.unit, t.starts, t.ends) THEN
      SELECT jsonb_agg(to_jsonb(a) ORDER BY a.from_on) INTO was FROM budget_amount a WHERE a.space_id = sid AND a.line_id = t.id;
      SELECT jsonb_agg(jsonb_build_object('space_id', sid, 'line_id', t.id, 'from_on', d.from_on, 'amount',
          coalesce((SELECT amount FROM budget_amount WHERE space_id = sid AND line_id = l.id AND from_on <= d.from_on
              ORDER BY from_on DESC LIMIT 1), 0)
          + coalesce((SELECT amount FROM budget_amount WHERE space_id = sid AND line_id = t.id AND from_on <= d.from_on
              ORDER BY from_on DESC LIMIT 1), 0)) ORDER BY d.from_on) INTO now_
        FROM (SELECT DISTINCT from_on FROM budget_amount WHERE space_id = sid AND line_id IN (l.id, t.id)) d;
    END IF;
    dropped := dropped || jsonb_build_object('row', to_jsonb(l), 'kept', t.id, 'was', was, 'now', now_,
      'amounts', (SELECT jsonb_agg(to_jsonb(a)) FROM budget_amount a WHERE a.space_id = sid AND a.line_id = l.id));
    DELETE FROM budget_line WHERE space_id = sid AND id = l.id;
    IF now_ IS NOT NULL THEN
      DELETE FROM budget_amount WHERE space_id = sid AND line_id = t.id;
      INSERT INTO budget_amount SELECT * FROM jsonb_populate_recordset(NULL::budget_amount, now_);
    END IF;
  END LOOP;
  RETURN jsonb_build_object('moved', moved, 'dropped', dropped);
END $$;
-- +goose StatementEnd

-- Takes move_budget_lines back; what changed since stays.
-- +goose StatementBegin
CREATE FUNCTION talent.return_budget_lines(p_data jsonb, p_from uuid, p_into uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := nullif(current_setting('app.space_id', true), '')::uuid;
  d jsonb;
  l budget_line;
  now_ jsonb;
BEGIN
  IF p_data IS NULL OR NOT is_member() THEN
    RETURN;
  END IF;
  UPDATE budget_line b SET category_id = p_from
    WHERE b.space_id = sid AND b.category_id = p_into
      AND b.id = ANY(ARRAY(SELECT jsonb_array_elements_text(p_data -> 'moved'))::uuid[])
      AND NOT EXISTS (SELECT FROM budget_line o WHERE o.space_id = sid AND o.budget_id = b.budget_id
        AND o.category_id = p_from AND o.side = b.side);
  FOR d IN SELECT * FROM jsonb_array_elements(p_data -> 'dropped') LOOP
    l := jsonb_populate_record(NULL::budget_line, d -> 'row');
    CONTINUE WHEN NOT EXISTS (SELECT FROM budget WHERE space_id = sid AND id = l.budget_id)
      OR EXISTS (SELECT FROM budget_line WHERE space_id = sid AND budget_id = l.budget_id AND category_id = l.category_id AND side = l.side);
    INSERT INTO budget_line SELECT (l).*;
    INSERT INTO budget_amount SELECT * FROM jsonb_populate_recordset(NULL::budget_amount, d -> 'amounts');
    SELECT jsonb_agg(to_jsonb(a) ORDER BY a.from_on) INTO now_ FROM budget_amount a
      WHERE a.space_id = sid AND a.line_id = (d ->> 'kept')::uuid;
    IF now_ = d -> 'now' THEN
      DELETE FROM budget_amount WHERE space_id = sid AND line_id = (d ->> 'kept')::uuid;
      INSERT INTO budget_amount SELECT * FROM jsonb_populate_recordset(NULL::budget_amount, d -> 'was');
    END IF;
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION talent.delete_category(p_id uuid, p_replacement uuid) RETURNS void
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
  PERFORM move_budget_lines(p_id, p_replacement);
  DELETE FROM category WHERE space_id = sid AND id = p_id;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION talent.merge_category(p_from uuid, p_into uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := nullif(current_setting('app.space_id', true), '')::uuid;
  f category;
  t category;
  children uuid[];
  splits uuid[];
  labels jsonb;
  budgets jsonb;
BEGIN
  PERFORM require_read_committed();
  IF NOT is_member() THEN
    RAISE EXCEPTION 'not_found' USING ERRCODE = '42501';
  END IF;
  PERFORM pg_advisory_xact_lock(hashtextextended('category:' || sid, 0));
  SELECT * INTO f FROM category WHERE space_id = sid AND id = p_from;
  SELECT * INTO t FROM category WHERE space_id = sid AND id = p_into;
  IF f.id IS NULL OR t.id IS NULL THEN
    RAISE EXCEPTION 'not_found' USING ERRCODE = '23503';
  END IF;
  -- An expense never becomes an income.
  IF p_from = p_into OR t.sense NOT IN (f.sense, 'both') THEN
    RAISE EXCEPTION 'category_replacement' USING ERRCODE = '23514';
  END IF;
  SELECT coalesce(array_agg(id), '{}') INTO children FROM category
    WHERE space_id = sid AND parent_id = p_from AND id <> p_into;
  -- Two levels: the subcategories need a target that is at the top.
  IF cardinality(children) > 0 AND t.parent_id IS NOT NULL AND t.parent_id <> p_from THEN
    RAISE EXCEPTION 'category_depth' USING ERRCODE = '23514';
  END IF;
  IF t.parent_id = p_from THEN
    UPDATE category SET parent_id = f.parent_id WHERE space_id = sid AND id = p_into;
  END IF;
  UPDATE category SET parent_id = p_into WHERE space_id = sid AND id = ANY(children);
  WITH moved AS (UPDATE split SET category_id = p_into WHERE space_id = sid AND category_id = p_from RETURNING id)
    SELECT coalesce(array_agg(id), '{}') INTO splits FROM moved;
  WITH moved AS (UPDATE known_label SET category_id = p_into WHERE space_id = sid AND category_id = p_from
      RETURNING kind, sense, label)
    SELECT coalesce(jsonb_agg(to_jsonb(moved)), '[]') INTO labels FROM moved;
  budgets := move_budget_lines(p_from, p_into);
  DELETE FROM category WHERE space_id = sid AND id = p_from;
  INSERT INTO merge SELECT sid, s.last_seq, current_setting('app.user_id')::uuid, 'category', p_from, p_into,
    jsonb_build_object('row', to_jsonb(f), 'splits', splits, 'labels', labels, 'children', children,
      'budgets', budgets,
      'raised', coalesce(t.parent_id = p_from, false))
  FROM space s WHERE s.id = sid;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION talent.unmerge(p_seq bigint, p_apply boolean) RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := nullif(current_setting('app.space_id', true), '')::uuid;
  uid uuid := nullif(current_setting('app.user_id', true), '')::uuid;
  m merge;
  ids uuid[];
  aliases uuid[];
  f category;
BEGIN
  PERFORM require_read_committed();
  IF NOT is_member() THEN
    RETURN false;
  END IF;
  SELECT * INTO m FROM merge WHERE space_id = sid AND seq = p_seq AND author = uid;
  IF NOT FOUND THEN
    RETURN false;
  END IF;
  IF m.kind = 'payee' THEN
    -- The name has since gone on to another payee.
    IF NOT EXISTS (SELECT FROM payee WHERE space_id = sid AND id = m.source AND merged_into = m.target) THEN
      RETURN false;
    END IF;
    IF NOT p_apply THEN
      RETURN true;
    END IF;
    ids := ARRAY(SELECT jsonb_array_elements_text(m.data -> 'ops'))::uuid[];
    aliases := ARRAY(SELECT jsonb_array_elements_text(m.data -> 'aliases'))::uuid[];
    UPDATE payee SET merged_into = NULL, shared = (m.data ->> 'shared')::boolean WHERE space_id = sid AND id = m.source;
    UPDATE payee SET merged_into = m.source,
        shared = id = ANY(ARRAY(SELECT jsonb_array_elements_text(m.data -> 'common'))::uuid[])
      WHERE space_id = sid AND id = ANY(aliases) AND merged_into = m.target;
    UPDATE operation SET payee_id = m.source WHERE space_id = sid AND id = ANY(ids) AND payee_id = m.target;
    UPDATE logo SET payee_id = m.source WHERE space_id = sid AND id = (m.data ->> 'logo')::uuid AND payee_id = m.target
      AND NOT EXISTS (SELECT FROM logo g WHERE g.space_id = sid AND g.payee_id = m.source);
    RETURN true;
  END IF;

  PERFORM pg_advisory_xact_lock(hashtextextended('category:' || sid, 0));
  IF EXISTS (SELECT FROM category WHERE space_id = sid AND id = m.source) THEN
    RETURN false;
  END IF;
  IF NOT p_apply THEN
    RETURN true;
  END IF;
  ids := ARRAY(SELECT jsonb_array_elements_text(m.data -> 'splits'))::uuid[];
  aliases := ARRAY(SELECT jsonb_array_elements_text(m.data -> 'children'))::uuid[];
  f := jsonb_populate_record(NULL::category, m.data -> 'row');
  -- At the top when its mother is no longer one.
  IF NOT EXISTS (SELECT FROM category WHERE space_id = sid AND id = f.parent_id AND parent_id IS NULL) THEN
    f.parent_id := NULL;
  END IF;
  INSERT INTO category SELECT (f).*;
  IF f.parent_id IS NULL THEN
    UPDATE category SET parent_id = m.source WHERE space_id = sid AND id = ANY(aliases) AND parent_id = m.target;
    -- A target that was raised from below goes back, if it has no subcategory of its own by now.
    IF (m.data ->> 'raised')::boolean AND NOT EXISTS (SELECT FROM category WHERE space_id = sid AND parent_id = m.target) THEN
      UPDATE category SET parent_id = m.source WHERE space_id = sid AND id = m.target AND parent_id IS NULL;
    END IF;
  END IF;
  UPDATE split SET category_id = m.source WHERE space_id = sid AND id = ANY(ids) AND category_id = m.target;
  UPDATE known_label k SET category_id = m.source FROM jsonb_array_elements(m.data -> 'labels') l
    WHERE k.space_id = sid AND k.kind = l ->> 'kind' AND k.sense = l ->> 'sense' AND k.label = l ->> 'label'
      AND k.category_id = m.target;
  PERFORM return_budget_lines(m.data -> 'budgets', m.source, m.target);
  RETURN true;
END $$;
-- +goose StatementEnd

ALTER TABLE talent.budget         ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.budget_account ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.budget_share   ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.budget_line    ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.budget_amount  ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.goal           ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;

GRANT SELECT, INSERT, DELETE ON talent.budget, talent.budget_account, talent.budget_share, talent.budget_line,
  talent.budget_amount, talent.goal TO talent_app;
GRANT UPDATE (name) ON talent.budget TO talent_app;
GRANT UPDATE (carry, ends) ON talent.budget_line TO talent_app;
GRANT UPDATE (name, target, due, account_id, currency) ON talent.goal TO talent_app;

-- A budget: read by who sees it, written by its owner. A new one has no account yet, and is its owner's.
CREATE POLICY read ON talent.budget FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND id IN (SELECT talent.budgets_seen()));
CREATE POLICY add ON talent.budget FOR INSERT TO talent_app
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND talent.is_member()
    AND (owner_id = nullif(current_setting('app.user_id', true), '')::uuid OR talent.is_restoring(space_id)));
CREATE POLICY change ON talent.budget FOR UPDATE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND id IN (SELECT talent.budgets_seen())
    AND owner_id = nullif(current_setting('app.user_id', true), '')::uuid);
CREATE POLICY remove ON talent.budget FOR DELETE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND id IN (SELECT talent.budgets_seen())
    AND owner_id = nullif(current_setting('app.user_id', true), '')::uuid);

-- What hangs on a budget follows it: the subquery asks the policy of the budget.
CREATE POLICY read ON talent.budget_account FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND budget_id IN (SELECT talent.budgets_seen()));
CREATE POLICY own ON talent.budget_account TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND EXISTS (SELECT FROM talent.budget b WHERE b.space_id = budget_account.space_id AND b.id = budget_id
      AND (b.owner_id = nullif(current_setting('app.user_id', true), '')::uuid OR talent.is_restoring(b.space_id))))
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint))
    AND EXISTS (SELECT FROM talent.budget b WHERE b.space_id = budget_account.space_id AND b.id = budget_id
      AND (b.owner_id = nullif(current_setting('app.user_id', true), '')::uuid OR talent.is_restoring(b.space_id))));

-- Who a budget is shared with is for its owner.
CREATE POLICY own ON talent.budget_share TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND EXISTS (SELECT FROM talent.budget b WHERE b.space_id = budget_share.space_id AND b.id = budget_id
      AND (b.owner_id = nullif(current_setting('app.user_id', true), '')::uuid OR talent.is_restoring(b.space_id))));

CREATE POLICY read ON talent.budget_line FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND budget_id IN (SELECT talent.budgets_seen()));
CREATE POLICY own ON talent.budget_line TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND EXISTS (SELECT FROM talent.budget b WHERE b.space_id = budget_line.space_id AND b.id = budget_id
      AND (b.owner_id = nullif(current_setting('app.user_id', true), '')::uuid OR talent.is_restoring(b.space_id))));

CREATE POLICY read ON talent.budget_amount FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND EXISTS (SELECT FROM talent.budget_line l WHERE l.space_id = budget_amount.space_id AND l.id = line_id));
CREATE POLICY own ON talent.budget_amount TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND EXISTS (SELECT FROM talent.budget_line l JOIN talent.budget b ON (b.space_id, b.id) = (l.space_id, l.budget_id)
      WHERE l.space_id = budget_amount.space_id AND l.id = line_id
      AND (b.owner_id = nullif(current_setting('app.user_id', true), '')::uuid OR talent.is_restoring(b.space_id))));

CREATE POLICY own ON talent.goal TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND (owner_id = nullif(current_setting('app.user_id', true), '')::uuid OR talent.is_restoring(space_id))
    AND account_id IN (SELECT talent.accounts_at(2::smallint)));

REVOKE ALL ON FUNCTION talent.budgets_seen(), talent.budget_shared_with_me(uuid), talent.move_budget_lines(uuid, uuid),
  talent.return_budget_lines(jsonb, uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.budgets_seen(), talent.budget_shared_with_me(uuid) TO talent_app;
ALTER FUNCTION talent.budgets_seen() OWNER TO talent_policy;
ALTER FUNCTION talent.budget_shared_with_me(uuid) OWNER TO talent_policy;
ALTER FUNCTION talent.move_budget_lines(uuid, uuid) OWNER TO talent_policy;
ALTER FUNCTION talent.return_budget_lines(jsonb, uuid, uuid) OWNER TO talent_policy;

GRANT SELECT, DELETE ON talent.budget, talent.budget_account, talent.budget_share, talent.budget_line,
  talent.budget_amount, talent.goal TO talent_policy;
GRANT INSERT ON talent.budget_line, talent.budget_amount TO talent_policy;
GRANT UPDATE (category_id) ON talent.budget_line TO talent_policy;

-- A category that goes takes its lines of budgets along; a family that is erased, its budgets and goals.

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
