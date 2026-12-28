-- +goose Up

-- Expenses that somebody else is to pay back. A claim is not money: nothing adds it to a balance or a
-- total of the books. It names operations by their id alone, like loan_record: deleting, correcting or
-- undoing one leaves nothing to repair here. Both tables go with their account, so purge_space needs no
-- change.
CREATE TABLE talent.claim (
  space_id      uuid    NOT NULL REFERENCES talent.space,
  operation_id  uuid    NOT NULL,
  -- That of the expense, kept up by follow_claims.
  account_id    uuid    NOT NULL,
  amount        numeric NOT NULL CHECK (amount > 0 AND amount < 1e15),
  from_payee_id uuid,
  closed_at     timestamptz,
  PRIMARY KEY (space_id, operation_id),
  FOREIGN KEY (space_id, account_id) REFERENCES talent.account ON DELETE CASCADE,
  FOREIGN KEY (space_id, from_payee_id) REFERENCES talent.payee ON DELETE SET NULL (from_payee_id)
);

-- What a money entry paid back of a claim. No link to the claim either: cancelling one and asking again
-- finds its parts, those on accounts out of the caller's sight included; without a claim none is read.
CREATE TABLE talent.claim_part (
  space_id          uuid    NOT NULL REFERENCES talent.space,
  operation_id      uuid    NOT NULL,
  account_id        uuid    NOT NULL,
  refund_id         uuid    NOT NULL,
  refund_account_id uuid    NOT NULL,
  amount            numeric NOT NULL CHECK (amount > 0 AND amount < 1e15),
  PRIMARY KEY (space_id, operation_id, refund_id),
  FOREIGN KEY (space_id, account_id) REFERENCES talent.account ON DELETE CASCADE,
  FOREIGN KEY (space_id, refund_account_id) REFERENCES talent.account ON DELETE CASCADE
);

ALTER TABLE talent.claim      ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.claim_part ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;

GRANT SELECT, INSERT, DELETE ON talent.claim, talent.claim_part TO talent_app;
GRANT UPDATE (amount, from_payee_id, closed_at) ON talent.claim TO talent_app;

CREATE POLICY read ON talent.claim FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint)));
CREATE POLICY change ON talent.claim TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));

-- A part is for who has the level on both accounts: the one of the expense alone does not learn that
-- anything arrived.
CREATE POLICY read ON talent.claim_part FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint))
    AND refund_account_id IN (SELECT talent.accounts_at(2::smallint)));
CREATE POLICY change ON talent.claim_part TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint))
    AND refund_account_id IN (SELECT talent.accounts_at(3::smallint)));

-- An operation that changes account takes its claim and its parts along, those on accounts out of the
-- mover's sight included. The accounts are read from the operation: the caller can point nowhere else.
-- +goose StatementBegin
CREATE FUNCTION talent.follow_claims(p_operation uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := nullif(current_setting('app.space_id', true), '')::uuid;
  acc uuid;
BEGIN
  IF NOT is_member() THEN
    RAISE EXCEPTION 'not_found' USING ERRCODE = '42501';
  END IF;
  SELECT account_id INTO acc FROM operation WHERE space_id = sid AND id = p_operation;
  IF acc IS NULL THEN
    RETURN;
  END IF;
  UPDATE claim SET account_id = acc WHERE space_id = sid AND operation_id = p_operation;
  UPDATE claim_part SET account_id = acc WHERE space_id = sid AND operation_id = p_operation;
  UPDATE claim_part SET refund_account_id = acc WHERE space_id = sid AND refund_id = p_operation;
END $$;
-- +goose StatementEnd
REVOKE EXECUTE ON FUNCTION talent.follow_claims(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.follow_claims(uuid) TO talent_app;
GRANT SELECT ON talent.operation TO talent_policy;
GRANT SELECT, UPDATE (account_id) ON talent.claim TO talent_policy;
GRANT SELECT, UPDATE (account_id, refund_account_id) ON talent.claim_part TO talent_policy;
ALTER FUNCTION talent.follow_claims(uuid) OWNER TO talent_policy;
