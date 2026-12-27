-- +goose Up

-- `talent import-export` writes back the history of a family with its own authors and dates. A space
-- is marked while that happens; only talent_auth sets the mark, so a request can never do the same.
ALTER TABLE talent.space ADD COLUMN restoring boolean NOT NULL DEFAULT false;
GRANT UPDATE (restoring, last_seq) ON talent.space TO talent_auth;

GRANT INSERT (at, action_ref) ON talent.change_log TO talent_app;
-- Any number, date and author; about the same things as policy add, and no other.
CREATE POLICY restore ON talent.change_log FOR INSERT TO talent_app
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND talent.is_member()
    AND EXISTS (SELECT FROM talent.space s WHERE s.id = change_log.space_id AND s.restoring)
    AND CASE
      WHEN account_id IS NOT NULL THEN account_id IN (SELECT talent.accounts_at(3::smallint))
      ELSE owner_id IS NULL OR owner_id = nullif(current_setting('app.user_id', true), '')::uuid
    END);
-- at may now be given: outside a restore it must still be that of the transaction.
CREATE POLICY dated ON talent.change_log AS RESTRICTIVE FOR INSERT TO talent_app
  WITH CHECK (at = now()
    OR EXISTS (SELECT FROM talent.space s WHERE s.id = change_log.space_id AND s.restoring));

ALTER POLICY author ON talent.operation
  WITH CHECK (created_by = nullif(current_setting('app.user_id', true), '')::uuid
    OR EXISTS (SELECT FROM talent.change_log c WHERE c.space_id = operation.space_id AND c.object = 'operation'
      AND c.object_id = operation.id AND c.action IN ('delete', 'undo') AND c.after IS NULL
      AND c.author = nullif(current_setting('app.user_id', true), '')::uuid
      AND c.before ->> 'created_by' = operation.created_by::text)
    OR EXISTS (SELECT FROM talent.space s WHERE s.id = operation.space_id AND s.restoring));

ALTER POLICY add ON talent.allocation
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint))
    AND (author = nullif(current_setting('app.user_id', true), '')::uuid
      OR EXISTS (SELECT FROM talent.space s WHERE s.id = allocation.space_id AND s.restoring)));

-- The tables of a new server have no statistics, and autovacuum does not see what a restore has not
-- committed: without them the checks read whole tables once per row written.
GRANT MAINTAIN ON talent.operation, talent.split, talent.bank_line, talent.allocation TO talent_policy;
-- +goose StatementBegin
CREATE FUNCTION talent.restore_analyze() RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
BEGIN
  IF is_member() AND EXISTS (SELECT FROM space
      WHERE id = nullif(current_setting('app.space_id', true), '')::uuid AND restoring) THEN
    ANALYZE operation, split, bank_line, allocation;
  END IF;
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION talent.restore_analyze() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.restore_analyze() TO talent_app;
ALTER FUNCTION talent.restore_analyze() OWNER TO talent_policy;

-- What a failed restore leaves, while nothing is in its books: a foreign key stops it otherwise.
GRANT DELETE ON talent.space, talent.membership, talent.app_user TO talent_policy;
GRANT SELECT ON talent.app_user TO talent_policy;
-- +goose StatementBegin
CREATE FUNCTION talent.drop_restoring(p_space uuid, p_people uuid[]) RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
BEGIN
  IF NOT EXISTS (SELECT FROM space WHERE id = p_space AND restoring) THEN
    RETURN false;
  END IF;
  DELETE FROM membership WHERE space_id = p_space;
  DELETE FROM space WHERE id = p_space;
  DELETE FROM app_user u WHERE u.id = ANY(p_people) AND NOT EXISTS (SELECT FROM membership m WHERE m.user_id = u.id);
  RETURN true;
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION talent.drop_restoring(uuid, uuid[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.drop_restoring(uuid, uuid[]) TO talent_auth;
ALTER FUNCTION talent.drop_restoring(uuid, uuid[]) OWNER TO talent_policy;

-- A restore writes back the history of the members as it was: joining again must not add to it.
-- +goose StatementBegin
CREATE FUNCTION talent.is_restoring(sid uuid) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
  SELECT EXISTS (SELECT FROM space WHERE id = sid AND restoring)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION talent.is_restoring(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.is_restoring(uuid) TO talent_app, talent_auth;
ALTER FUNCTION talent.is_restoring(uuid) OWNER TO talent_policy;

DROP TRIGGER history ON talent.membership;
CREATE TRIGGER history AFTER INSERT OR UPDATE ON talent.membership
  FOR EACH ROW WHEN (NOT talent.is_restoring(NEW.space_id)) EXECUTE FUNCTION talent.membership_changed();
CREATE TRIGGER history_gone AFTER DELETE ON talent.membership
  FOR EACH ROW WHEN (NOT talent.is_restoring(OLD.space_id)) EXECUTE FUNCTION talent.membership_changed();

-- A statement is restored under the name of who opened it.
ALTER POLICY own_name ON talent.statement
  WITH CHECK (author = nullif(current_setting('app.user_id', true), '')::uuid OR talent.is_restoring(space_id));
