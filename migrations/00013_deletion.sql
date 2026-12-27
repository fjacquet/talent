-- +goose Up

-- Deleting a family (ESP-5). From then on nobody reaches it, the operator may take it back for 720
-- hours (30 days), and after that every row of it is erased. Only talent_policy functions do any of
-- this: no role of the application may write deleted_at or delete a space.
ALTER TABLE talent.space ADD COLUMN deleted_at timestamptz;
CREATE INDEX ON talent.space (deleted_at) WHERE deleted_at IS NOT NULL;
GRANT UPDATE (deleted_at) ON talent.space TO talent_policy;

-- The policies ask one of these three: a deleted family has no member, no administrator and no account.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION talent.is_member() RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  SELECT EXISTS (
    SELECT FROM membership m JOIN space s ON s.id = m.space_id AND s.deleted_at IS NULL
    WHERE m.space_id = nullif(current_setting('app.space_id', true), '')::uuid
      AND m.user_id  = nullif(current_setting('app.user_id',  true), '')::uuid)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION talent.is_admin() RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  SELECT EXISTS (
    SELECT FROM membership m JOIN space s ON s.id = m.space_id AND s.deleted_at IS NULL
    WHERE m.space_id = nullif(current_setting('app.space_id', true), '')::uuid
      AND m.user_id  = nullif(current_setting('app.user_id',  true), '')::uuid
      AND m.role = 'admin')
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION talent.accounts_at(min smallint) RETURNS SETOF uuid
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  SELECT a.account_id
  FROM account_access a JOIN membership m USING (space_id, user_id)
    JOIN space s ON s.id = a.space_id AND s.deleted_at IS NULL
  WHERE a.space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND a.user_id  = nullif(current_setting('app.user_id',  true), '')::uuid
    AND a.level >= min
$$;
-- +goose StatementEnd

-- Leaving was the one policy that asked none of them (00009).
ALTER POLICY remove ON talent.membership
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND talent.is_member()
    AND (user_id = nullif(current_setting('app.user_id', true), '')::uuid OR talent.is_admin()));

-- The caller names the family by the setting of its transaction, and must administer it. A link into
-- the family does not come back with it.
-- +goose StatementBegin
CREATE FUNCTION talent.delete_space() RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := nullif(current_setting('app.space_id', true), '')::uuid;
BEGIN
  IF NOT is_admin() THEN
    RETURN false;
  END IF;
  DELETE FROM invitation WHERE space_id = sid;
  UPDATE space SET deleted_at = now() WHERE id = sid;
  RETURN true;
END $$;
-- +goose StatementEnd

-- For the operator, while the 720 hours last.
-- +goose StatementBegin
CREATE FUNCTION talent.restore_space(p_space uuid) RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
BEGIN
  UPDATE space SET deleted_at = NULL WHERE id = p_space AND deleted_at > now() - interval '720 hours';
  RETURN FOUND;
END $$;
-- +goose StatementEnd

-- A family whose time is up: no request reaches it, and its rules no longer hold its rows back.
-- +goose StatementBegin
CREATE FUNCTION talent.is_due(sid uuid) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  SELECT EXISTS (SELECT FROM space WHERE id = sid AND deleted_at <= now() - interval '720 hours')
$$;
-- +goose StatementEnd

-- What refuses a deletion in a family that lives stands aside for one that is due.
DROP TRIGGER locked ON talent.operation;
CREATE TRIGGER locked AFTER INSERT OR UPDATE ON talent.operation
  FOR EACH ROW EXECUTE FUNCTION talent.check_locked();
CREATE TRIGGER locked_delete AFTER DELETE ON talent.operation
  FOR EACH ROW WHEN (NOT talent.is_due(OLD.space_id)) EXECUTE FUNCTION talent.check_locked();
DROP TRIGGER locked ON talent.split;
CREATE TRIGGER locked AFTER INSERT OR UPDATE ON talent.split
  FOR EACH ROW EXECUTE FUNCTION talent.check_locked();
CREATE TRIGGER locked_delete AFTER DELETE ON talent.split
  FOR EACH ROW WHEN (NOT talent.is_due(OLD.space_id)) EXECUTE FUNCTION talent.check_locked();
DROP TRIGGER locked ON talent.bank_line;
CREATE TRIGGER locked AFTER INSERT ON talent.bank_line
  FOR EACH ROW EXECUTE FUNCTION talent.check_bank_locked();
CREATE TRIGGER locked_delete AFTER DELETE ON talent.bank_line
  FOR EACH ROW WHEN (NOT talent.is_due(OLD.space_id)) EXECUTE FUNCTION talent.check_bank_locked();
DROP TRIGGER locked ON talent.allocation;
CREATE TRIGGER locked AFTER INSERT ON talent.allocation
  FOR EACH ROW EXECUTE FUNCTION talent.check_bank_locked();
CREATE TRIGGER locked_delete AFTER DELETE ON talent.allocation
  FOR EACH ROW WHEN (NOT talent.is_due(OLD.space_id)) EXECUTE FUNCTION talent.check_bank_locked();
DROP TRIGGER rules ON talent.statement;
CREATE TRIGGER rules AFTER INSERT OR UPDATE ON talent.statement
  FOR EACH ROW EXECUTE FUNCTION talent.check_statement();
CREATE TRIGGER rules_delete AFTER DELETE ON talent.statement
  FOR EACH ROW WHEN (NOT talent.is_due(OLD.space_id)) EXECUTE FUNCTION talent.check_statement();
-- And the history of the members is not written for a family that is being erased.
DROP TRIGGER history_gone ON talent.membership;
CREATE TRIGGER history_gone AFTER DELETE ON talent.membership
  FOR EACH ROW WHEN (NOT talent.is_restoring(OLD.space_id) AND NOT talent.is_due(OLD.space_id))
  EXECUTE FUNCTION talent.membership_changed();

GRANT SELECT, DELETE ON talent.account, talent.account_private, talent.account_access, talent.account_view,
  talent.category, talent.payee, talent.operation, talent.split, talent.change_log, talent.logo,
  talent.known_label, talent.known_site, talent.import, talent.import_row, talent.import_account,
  talent.bank_line, talent.allocation, talent.statement, talent.statement_tick, talent.invitation, talent.merge TO talent_policy;

-- The person behind an account that is deleted, or one of an erased family: gone when they belong to
-- no family and have no way to sign in. Their row stays, with their name and no way in, while the
-- history of a family speaks of them.
GRANT SELECT ON talent.credential, talent.recovery_code, talent.session TO talent_policy;
GRANT DELETE ON talent.session TO talent_policy;
-- +goose StatementBegin
CREATE FUNCTION talent.forget_person(p_user uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
BEGIN
  IF EXISTS (SELECT FROM membership WHERE user_id = p_user)
     OR EXISTS (SELECT FROM credential WHERE user_id = p_user)
     OR EXISTS (SELECT FROM recovery_code WHERE user_id = p_user)
     OR EXISTS (SELECT FROM change_log WHERE object = 'membership' AND object_id = p_user) THEN
    RETURN;
  END IF;
  -- All or nothing: their sessions and links stay with a row that stays.
  BEGIN
    DELETE FROM session WHERE user_id = p_user;
    DELETE FROM invitation WHERE user_id = p_user OR created_by = p_user;
    DELETE FROM app_user WHERE id = p_user;
  EXCEPTION WHEN foreign_key_violation THEN
    -- They signed something that stays.
  END;
END $$;
-- +goose StatementEnd

-- Erases one family that is due, whole or not at all, and says whether it did. One copy of the server
-- works at a time. A table of a family that is missing here fails TestPurge.
-- +goose StatementBegin
CREATE FUNCTION talent.purge_space(p_space uuid) RETURNS boolean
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
  DELETE FROM allocation      WHERE space_id = sid;
  DELETE FROM bank_line       WHERE space_id = sid;
  DELETE FROM import_row      WHERE space_id = sid;
  DELETE FROM import_account  WHERE space_id = sid;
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

REVOKE ALL ON FUNCTION talent.delete_space(), talent.restore_space(uuid), talent.is_due(uuid),
  talent.purge_space(uuid), talent.forget_person(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.delete_space() TO talent_app;
-- The conditions of the triggers are asked by whoever deletes.
GRANT EXECUTE ON FUNCTION talent.is_due(uuid) TO talent_app, talent_auth;
GRANT EXECUTE ON FUNCTION talent.restore_space(uuid), talent.purge_space(uuid), talent.forget_person(uuid) TO talent_auth;
ALTER FUNCTION talent.delete_space() OWNER TO talent_policy;
ALTER FUNCTION talent.restore_space(uuid) OWNER TO talent_policy;
ALTER FUNCTION talent.is_due(uuid) OWNER TO talent_policy;
ALTER FUNCTION talent.purge_space(uuid) OWNER TO talent_policy;
ALTER FUNCTION talent.forget_person(uuid) OWNER TO talent_policy;
