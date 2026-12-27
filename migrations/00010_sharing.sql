-- +goose Up

-- Removing a member, naming an administrator, and the history of both.

-- A closed account keeps its holder for the history, member or not (droits.md). The cascade of the
-- foreign key could not spare that one row: membership_changed removes the others, check_access_member
-- keeps a right from being given to a stranger. accounts_at joins membership, so a row left behind
-- opens nothing.
ALTER TABLE talent.account_access DROP CONSTRAINT account_access_space_id_user_id_fkey;

-- +goose StatementBegin
CREATE FUNCTION talent.check_access_member() RETURNS trigger
LANGUAGE plpgsql SET search_path = talent, pg_temp AS $$
BEGIN
  IF NOT EXISTS (SELECT FROM membership WHERE space_id = NEW.space_id AND user_id = NEW.user_id) THEN
    RAISE EXCEPTION 'not_found' USING ERRCODE = '23503';
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd
-- AFTER the row, like check_locked: row-level security refuses first.
CREATE TRIGGER member AFTER INSERT ON talent.account_access
  FOR EACH ROW EXECUTE FUNCTION talent.check_access_member();

-- Every change of membership, from whichever side, goes in the history under a number of its own.
-- A removal takes the member's rights with it; check_last_holder refuses it while one of them is the
-- only holder's right on an open account.
-- +goose StatementBegin
CREATE FUNCTION talent.membership_changed() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := CASE WHEN TG_OP = 'DELETE' THEN OLD.space_id ELSE NEW.space_id END;
  who uuid := CASE WHEN TG_OP = 'DELETE' THEN OLD.user_id ELSE NEW.user_id END;
  me  uuid;
  n   bigint;
BEGIN
  IF TG_OP = 'UPDATE' AND OLD.role = NEW.role THEN
    RETURN NULL;
  END IF;
  -- Joining happens before any identity exists: the person themselves.
  me := coalesce(nullif(current_setting('app.user_id', true), '')::uuid, who);
  UPDATE space SET last_seq = last_seq + 1 WHERE id = sid RETURNING last_seq INTO n;
  INSERT INTO change_log (space_id, seq, object, object_id, action, author, before, after)
  VALUES (sid, n, 'membership', who,
    CASE TG_OP WHEN 'INSERT' THEN 'create' WHEN 'UPDATE' THEN 'update' ELSE 'delete' END, me,
    CASE WHEN TG_OP <> 'INSERT' THEN jsonb_build_object('role', OLD.role) END,
    CASE WHEN TG_OP <> 'DELETE' THEN jsonb_build_object('role', NEW.role) END);
  IF TG_OP = 'DELETE' THEN
    WITH gone AS (
      DELETE FROM account_access a WHERE a.space_id = sid AND a.user_id = who AND NOT (a.level = 4
        AND EXISTS (SELECT FROM account c WHERE c.space_id = sid AND c.id = a.account_id AND c.closed_at IS NOT NULL)
        AND NOT EXISTS (SELECT FROM account_access o JOIN membership m USING (space_id, user_id)
          WHERE o.space_id = sid AND o.account_id = a.account_id AND o.level = 4))
      RETURNING a.account_id, a.level)
    INSERT INTO change_log (space_id, seq, object, object_id, account_id, action, author, before, after)
    SELECT sid, n, 'access', who, account_id, 'delete', me,
      jsonb_build_object('user_id', who, 'level', (ARRAY['balance', 'read', 'edit', 'holder'])[level]),
      jsonb_build_object('user_id', who, 'level', 'none')
    FROM gone;
  END IF;
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER history AFTER INSERT OR UPDATE OR DELETE ON talent.membership
  FOR EACH ROW EXECUTE FUNCTION talent.membership_changed();

-- SECURITY DEFINER for the reason of is_member.
-- +goose StatementBegin
CREATE FUNCTION talent.is_admin() RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  SELECT EXISTS (
    SELECT FROM membership
    WHERE space_id = nullif(current_setting('app.space_id', true), '')::uuid
      AND user_id  = nullif(current_setting('app.user_id',  true), '')::uuid
      AND role = 'admin')
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION talent.check_access_member(), talent.membership_changed(), talent.is_admin() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.is_admin() TO talent_app;
ALTER FUNCTION talent.is_admin() OWNER TO talent_policy;
ALTER FUNCTION talent.membership_changed() OWNER TO talent_policy;
GRANT INSERT ON talent.change_log TO talent_policy;
GRANT DELETE ON talent.account_access TO talent_policy;

-- An administrator removes anyone, anyone leaves; an administrator names another, and steps down
-- alone. check_last_admin keeps one.
GRANT DELETE, UPDATE (role) ON talent.membership TO talent_app;
CREATE POLICY remove ON talent.membership FOR DELETE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND (user_id = nullif(current_setting('app.user_id', true), '')::uuid OR talent.is_admin()));
CREATE POLICY role ON talent.membership FOR UPDATE TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND talent.is_admin())
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND (role = 'admin' OR user_id = nullif(current_setting('app.user_id', true), '')::uuid));

-- A right left on a closed account reads nothing, so it makes no payee common: share_payees of 00003,
-- with the membership of the reader.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION talent.share_payees() RETURNS trigger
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
  FROM operation o JOIN account_access a USING (space_id, account_id) JOIN membership m USING (space_id, user_id)
  WHERE p.space_id = NEW.space_id AND NOT p.shared
    AND o.space_id = p.space_id AND o.payee_id = p.id AND (o.id = op OR o.account_id = acc)
    AND a.user_id <> p.owner_id AND a.level >= 2;
  RETURN NULL;
END $$;
-- +goose StatementEnd
