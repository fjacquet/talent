-- +goose Up

-- Hard to change (a rent, a premium) or not, as the family chose; absent: what is proposed.
ALTER TABLE talent.category ADD COLUMN fixed boolean;
GRANT UPDATE (fixed) ON talent.category TO talent_app;

-- What is followed apart from the budget of the month: works, a journey. It is the family's, as a category
-- is; what each person sees in it are the operations they read. It goes with its space, so purge_space
-- needs no change.
CREATE TABLE talent.project (
  space_id  uuid    NOT NULL REFERENCES talent.space ON DELETE CASCADE,
  id        uuid    NOT NULL,
  name      text    NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
  currency  text    NOT NULL REFERENCES talent.currency,
  amount    numeric NOT NULL CHECK (amount > 0 AND amount < 1e15),
  closed_at timestamptz,
  PRIMARY KEY (space_id, id)
);
ALTER TABLE talent.project ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
GRANT SELECT, INSERT, DELETE ON talent.project TO talent_app;
GRANT UPDATE (name, amount, closed_at) ON talent.project TO talent_app;
CREATE POLICY member ON talent.project TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND talent.is_member());

-- Deleting a project lets its operations go, those out of the caller's sight included, and says nothing of them.
ALTER TABLE talent.operation ADD COLUMN project_id uuid,
  ADD FOREIGN KEY (space_id, project_id) REFERENCES talent.project ON DELETE SET NULL (project_id);
CREATE INDEX ON talent.operation (space_id, project_id) WHERE project_id IS NOT NULL;
GRANT INSERT (project_id), UPDATE (project_id) ON talent.operation TO talent_app;

-- As in 00003, the project being free to change on a closed account too, like the payee and the note.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION talent.check_locked() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  free constant text[] := '{note,payee_id,project_id,version,op_date,book_date}';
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

-- An account deleted with all it holds takes along what the imports kept of it: the lines as read, and the
-- import itself, whoever made it, once nothing of it is left on another account.
-- +goose StatementBegin
CREATE FUNCTION talent.forget_imports(p_account uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := nullif(current_setting('app.space_id', true), '')::uuid;
BEGIN
  IF p_account NOT IN (SELECT accounts_at(4::smallint)) THEN
    RAISE EXCEPTION 'not_found' USING ERRCODE = '42501';
  END IF;
  DELETE FROM history_entry WHERE space_id = sid AND account_id = p_account;
  DELETE FROM import i WHERE i.space_id = sid AND i.state = 'done'
    AND EXISTS (SELECT FROM import_account x WHERE x.space_id = sid AND x.import_id = i.id AND x.account_id = p_account)
    AND NOT EXISTS (SELECT FROM import_account x WHERE x.space_id = sid AND x.import_id = i.id AND x.account_id <> p_account)
    AND NOT EXISTS (SELECT FROM bank_line l WHERE l.space_id = sid AND l.import_id = i.id)
    AND NOT EXISTS (SELECT FROM history_entry h WHERE h.space_id = sid AND h.import_id = i.id);
  DELETE FROM import_row r USING import i WHERE r.space_id = sid AND r.account_id = p_account
    AND i.space_id = sid AND i.id = r.import_id AND i.state = 'done';
END $$;
-- +goose StatementEnd
REVOKE EXECUTE ON FUNCTION talent.forget_imports(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.forget_imports(uuid) TO talent_app;
GRANT SELECT, DELETE ON talent.import, talent.import_row, talent.import_account TO talent_policy;
GRANT SELECT, DELETE ON talent.history_entry TO talent_policy;
ALTER FUNCTION talent.forget_imports(uuid) OWNER TO talent_policy;

-- Those left by the accounts deleted since version 0.9.1: they name accounts that are all gone.
SET LOCAL ROLE talent_policy;
DELETE FROM talent.import i WHERE i.state = 'done'
  AND EXISTS (SELECT FROM talent.import_account x WHERE x.space_id = i.space_id AND x.import_id = i.id)
  AND NOT EXISTS (SELECT FROM talent.import_account x WHERE x.space_id = i.space_id AND x.import_id = i.id AND x.account_id IS NOT NULL)
  AND NOT EXISTS (SELECT FROM talent.bank_line l WHERE l.space_id = i.space_id AND l.import_id = i.id)
  AND NOT EXISTS (SELECT FROM talent.history_entry h WHERE h.space_id = i.space_id AND h.import_id = i.id);
RESET ROLE;
