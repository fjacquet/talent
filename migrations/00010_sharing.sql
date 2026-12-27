-- +goose Up

-- Removing a member, naming an administrator, and the history of both.

-- A closed account keeps its holder for the history, member or not (droits.md). The cascade of the
-- foreign key could not spare that one row: membership_changed removes the others, check_access_member
-- keeps a right from being given to a stranger. accounts_at joins membership, so a row left behind
-- opens nothing.
ALTER TABLE talent.account_access DROP CONSTRAINT account_access_space_id_user_id_fkey;

-- The membership is locked as the foreign key locked it: a removal under way is waited for. SECURITY
-- DEFINER, because a lock asks for the UPDATE policy, which a holder does not pass.
-- +goose StatementBegin
CREATE FUNCTION talent.check_access_member() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
BEGIN
  PERFORM FROM membership WHERE space_id = NEW.space_id AND user_id = NEW.user_id FOR KEY SHARE;
  IF NOT FOUND THEN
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
  -- The links of someone who leaves, or stops administering, are gone for good.
  IF TG_OP = 'DELETE' OR NEW.role <> 'admin' THEN
    DELETE FROM invitation WHERE space_id = sid AND created_by = who AND used_at IS NULL;
  END IF;
  -- A right left on a closed account reads again: what was used there meanwhile becomes common.
  IF TG_OP = 'INSERT' THEN
    UPDATE payee p SET shared = true
    FROM operation o JOIN account_access a USING (space_id, account_id)
    WHERE p.space_id = sid AND NOT p.shared AND o.space_id = sid AND o.payee_id = p.id
      AND a.user_id = who AND p.owner_id <> who AND a.level >= 2;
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
ALTER FUNCTION talent.check_access_member() OWNER TO talent_policy;
GRANT SELECT, DELETE ON talent.invitation TO talent_policy;
-- To lock the row it checks.
GRANT UPDATE (role) ON talent.membership TO talent_policy;
GRANT INSERT ON talent.change_log TO talent_policy;
GRANT DELETE ON talent.account_access TO talent_policy;

-- A link does not let back in someone removed after it was made: the number of the space when it was
-- made says which came first, with no clock.
ALTER TABLE talent.invitation ADD COLUMN after_seq bigint;

-- What a join does before it takes a member link: locks the space, then the membership of the author,
-- in the order of a removal, so that one under way is waited for. True when joiner has been removed
-- since the link was made. The sign-in role reads nothing of the history itself.
-- +goose StatementBegin
CREATE FUNCTION talent.hold_invitation(p_hash bytea, p_joiner uuid) RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
BEGIN
  PERFORM FROM space s JOIN invitation i ON i.space_id = s.id WHERE i.token_hash = p_hash FOR NO KEY UPDATE OF s;
  PERFORM FROM membership m JOIN invitation i ON i.space_id = m.space_id AND i.created_by = m.user_id
    WHERE i.token_hash = p_hash FOR SHARE OF m;
  RETURN EXISTS (SELECT FROM invitation i JOIN change_log c ON c.space_id = i.space_id
    WHERE i.token_hash = p_hash AND c.object = 'membership' AND c.object_id = p_joiner AND c.after IS NULL
      AND c.seq > coalesce(i.after_seq, 0));
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION talent.hold_invitation(bytea, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.hold_invitation(bytea, uuid) TO talent_auth;
ALTER FUNCTION talent.hold_invitation(bytea, uuid) OWNER TO talent_policy;

-- The names of those who have left stay readable where their history is.
CREATE POLICY former_read ON talent.app_user FOR SELECT TO talent_app
  USING (talent.is_member() AND EXISTS (
    SELECT FROM talent.change_log c
    WHERE c.space_id = nullif(current_setting('app.space_id', true), '')::uuid
      AND c.object = 'membership' AND c.object_id = app_user.id));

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
