-- +goose Up

-- Merging categories and payees (CNF-2). A merge reaches operations that its author does not see, so
-- definer functions do it and take it back, and what they need for that is in a table no one reads.

-- A merged payee stays, as another name of its target: history can still name it, a bank that writes
-- the old name finds the new one, and the merge comes apart exactly.
ALTER TABLE talent.payee ADD COLUMN merged_into uuid,
  ADD FOREIGN KEY (space_id, merged_into) REFERENCES talent.payee;

CREATE TABLE talent.merge (
  space_id uuid   NOT NULL REFERENCES talent.space,
  seq      bigint NOT NULL,
  author   uuid   NOT NULL REFERENCES talent.app_user,
  kind     text   NOT NULL CHECK (kind IN ('category', 'payee')),
  source   uuid   NOT NULL,
  target   uuid   NOT NULL,
  data     jsonb  NOT NULL,
  PRIMARY KEY (space_id, seq)
);
-- No policy and no grant for talent_app: only the functions below read it.
ALTER TABLE talent.merge ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;

-- What is written with a merged payee, by an older undo for instance, goes to its target.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION talent.check_payee() RETURNS trigger
LANGUAGE plpgsql SET search_path = talent, pg_temp AS $$
DECLARE
  target uuid;
BEGIN
  SELECT coalesce(merged_into, id) INTO target FROM payee WHERE space_id = NEW.space_id AND id = NEW.payee_id;
  IF target IS NULL THEN
    RAISE EXCEPTION 'not_found' USING ERRCODE = '23503';
  END IF;
  NEW.payee_id := target;
  RETURN NEW;
END $$;
-- +goose StatementEnd

-- Common for good, save when the merge that made a name common is taken back.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION talent.keep_shared() RETURNS trigger
LANGUAGE plpgsql SET search_path = talent, pg_temp AS $$
BEGIN
  IF current_user <> 'talent_policy' THEN
    NEW.shared := OLD.shared OR NEW.shared;
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION talent.merge_category(p_from uuid, p_into uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := nullif(current_setting('app.space_id', true), '')::uuid;
  f category;
  t category;
  children uuid[];
  splits uuid[];
  labels jsonb;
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
  DELETE FROM category WHERE space_id = sid AND id = p_from;
  INSERT INTO merge SELECT sid, s.last_seq, current_setting('app.user_id')::uuid, 'category', p_from, p_into,
    jsonb_build_object('row', to_jsonb(f), 'splits', splits, 'labels', labels, 'children', children,
      'raised', coalesce(t.parent_id = p_from, false))
  FROM space s WHERE s.id = sid;
END $$;
-- +goose StatementEnd

-- A payee is the caller's to merge when they see it; one that is common never becomes private again.
-- +goose StatementBegin
CREATE FUNCTION talent.merge_payee(p_from uuid, p_into uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := nullif(current_setting('app.space_id', true), '')::uuid;
  uid uuid := nullif(current_setting('app.user_id', true), '')::uuid;
  f payee;
  t payee;
  ops uuid[];
  aliases uuid[];
  logo_moved uuid;
BEGIN
  PERFORM require_read_committed();
  IF NOT is_member() THEN
    RAISE EXCEPTION 'not_found' USING ERRCODE = '42501';
  END IF;
  SELECT * INTO f FROM payee WHERE space_id = sid AND id = p_from AND merged_into IS NULL AND (shared OR owner_id = uid);
  SELECT * INTO t FROM payee WHERE space_id = sid AND id = p_into AND merged_into IS NULL AND (shared OR owner_id = uid);
  IF f.id IS NULL OR t.id IS NULL THEN
    RAISE EXCEPTION 'not_found' USING ERRCODE = '23503';
  END IF;
  IF p_from = p_into OR f.shared AND NOT t.shared THEN
    RAISE EXCEPTION 'merge_private' USING ERRCODE = '23514';
  END IF;
  SELECT coalesce(array_agg(id), '{}') INTO aliases FROM payee WHERE space_id = sid AND merged_into = p_from;
  UPDATE payee SET merged_into = p_into, shared = shared OR t.shared WHERE space_id = sid AND (id = p_from OR id = ANY(aliases));
  WITH moved AS (UPDATE operation SET payee_id = p_into WHERE space_id = sid AND payee_id = p_from RETURNING id)
    SELECT coalesce(array_agg(id), '{}') INTO ops FROM moved;
  -- The logo of the target stays; else that of the other goes to it.
  IF NOT EXISTS (SELECT FROM logo WHERE space_id = sid AND payee_id = p_into) THEN
    UPDATE logo SET payee_id = p_into WHERE space_id = sid AND payee_id = p_from RETURNING id INTO logo_moved;
  END IF;
  INSERT INTO merge SELECT sid, s.last_seq, uid, 'payee', p_from, p_into,
    jsonb_build_object('ops', ops, 'aliases', aliases, 'shared', f.shared, 'logo', logo_moved)
  FROM space s WHERE s.id = sid;
END $$;
-- +goose StatementEnd

-- Takes back the caller's merge of the action p_seq, or only says whether it can be. Everything it moved
-- must still be where it put it: false otherwise, whether or not the caller sees what changed.
-- +goose StatementBegin
CREATE FUNCTION talent.unmerge(p_seq bigint, p_apply boolean) RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := nullif(current_setting('app.space_id', true), '')::uuid;
  uid uuid := nullif(current_setting('app.user_id', true), '')::uuid;
  m merge;
  ids uuid[];
  aliases uuid[];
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
    ids := ARRAY(SELECT jsonb_array_elements_text(m.data -> 'ops'))::uuid[];
    aliases := ARRAY(SELECT jsonb_array_elements_text(m.data -> 'aliases'))::uuid[];
    IF NOT EXISTS (SELECT FROM payee WHERE space_id = sid AND id = m.source AND merged_into = m.target)
       OR NOT EXISTS (SELECT FROM payee WHERE space_id = sid AND id = m.target AND merged_into IS NULL)
       OR (SELECT count(*) FROM payee WHERE space_id = sid AND id = ANY(aliases) AND merged_into = m.target) <> cardinality(aliases)
       OR (SELECT count(*) FROM operation WHERE space_id = sid AND id = ANY(ids) AND payee_id = m.target) <> cardinality(ids)
       OR m.data ->> 'logo' IS NOT NULL AND NOT EXISTS
         (SELECT FROM logo WHERE space_id = sid AND id = (m.data ->> 'logo')::uuid AND payee_id = m.target) THEN
      RETURN false;
    END IF;
    IF NOT p_apply THEN
      RETURN true;
    END IF;
    UPDATE payee SET merged_into = NULL, shared = (m.data ->> 'shared')::boolean WHERE space_id = sid AND id = m.source;
    UPDATE payee SET merged_into = m.source WHERE space_id = sid AND id = ANY(aliases);
    UPDATE operation SET payee_id = m.source WHERE space_id = sid AND id = ANY(ids);
    UPDATE logo SET payee_id = m.source WHERE space_id = sid AND id = (m.data ->> 'logo')::uuid;
    RETURN true;
  END IF;

  PERFORM pg_advisory_xact_lock(hashtextextended('category:' || sid, 0));
  ids := ARRAY(SELECT jsonb_array_elements_text(m.data -> 'splits'))::uuid[];
  aliases := ARRAY(SELECT jsonb_array_elements_text(m.data -> 'children'))::uuid[];
  IF EXISTS (SELECT FROM category WHERE space_id = sid AND id = m.source)
     OR NOT EXISTS (SELECT FROM category WHERE space_id = sid AND id = m.target)
     -- Its mother, which it goes back under.
     OR m.data -> 'row' ->> 'parent_id' IS NOT NULL AND NOT EXISTS (SELECT FROM category
       WHERE space_id = sid AND id = (m.data -> 'row' ->> 'parent_id')::uuid AND parent_id IS NULL)
     OR (SELECT count(*) FROM split WHERE space_id = sid AND id = ANY(ids) AND category_id = m.target) <> cardinality(ids)
     OR (SELECT count(*) FROM category WHERE space_id = sid AND id = ANY(aliases) AND parent_id = m.target) <> cardinality(aliases)
     OR (SELECT count(*) FROM jsonb_array_elements(m.data -> 'labels') l JOIN known_label k ON k.space_id = sid
           AND k.kind = l ->> 'kind' AND k.sense = l ->> 'sense' AND k.label = l ->> 'label' AND k.category_id = m.target)
        <> jsonb_array_length(m.data -> 'labels')
     -- A target that was raised takes its subcategory place back only with no child of its own.
     OR (m.data ->> 'raised')::boolean AND EXISTS (SELECT FROM category
       WHERE space_id = sid AND parent_id = m.target AND id <> ALL(aliases)) THEN
    RETURN false;
  END IF;
  IF NOT p_apply THEN
    RETURN true;
  END IF;
  INSERT INTO category SELECT * FROM jsonb_populate_record(NULL::category, m.data -> 'row');
  UPDATE category SET parent_id = m.source WHERE space_id = sid AND id = ANY(aliases);
  IF (m.data ->> 'raised')::boolean THEN
    UPDATE category SET parent_id = m.source WHERE space_id = sid AND id = m.target;
  END IF;
  UPDATE split SET category_id = m.source WHERE space_id = sid AND id = ANY(ids);
  UPDATE known_label k SET category_id = m.source FROM jsonb_array_elements(m.data -> 'labels') l
    WHERE k.space_id = sid AND k.kind = l ->> 'kind' AND k.sense = l ->> 'sense' AND k.label = l ->> 'label';
  RETURN true;
END $$;
-- +goose StatementEnd

-- A merge is an action that « Défaire » takes back, like those on operations.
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
    WHERE c.space_id = sid AND c.author = uid AND (c.object = 'operation' OR c.action = 'merge') AND c.undoes IS NULL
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

REVOKE ALL ON FUNCTION talent.merge_category(uuid, uuid), talent.merge_payee(uuid, uuid), talent.unmerge(bigint, boolean) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.merge_category(uuid, uuid), talent.merge_payee(uuid, uuid), talent.unmerge(bigint, boolean) TO talent_app;
ALTER FUNCTION talent.merge_category(uuid, uuid) OWNER TO talent_policy;
ALTER FUNCTION talent.merge_payee(uuid, uuid) OWNER TO talent_policy;
ALTER FUNCTION talent.unmerge(bigint, boolean) OWNER TO talent_policy;
GRANT SELECT, INSERT ON talent.merge TO talent_policy;
GRANT INSERT ON talent.category TO talent_policy;
GRANT UPDATE (parent_id) ON talent.category TO talent_policy;
GRANT SELECT ON talent.known_label, talent.logo TO talent_policy;
GRANT UPDATE (category_id) ON talent.known_label TO talent_policy;
GRANT UPDATE (payee_id) ON talent.logo TO talent_policy;
GRANT UPDATE (payee_id) ON talent.operation TO talent_policy;
GRANT UPDATE (merged_into) ON talent.payee TO talent_policy;
GRANT SELECT (action) ON talent.change_log TO talent_policy;
