-- +goose Up

-- Loans. An account of this type owes: its balance is minus the capital still due. What it costs is
-- never stored: the table is computed on reading from that balance and the terms below. Every table
-- goes with its account, so purge_space needs no change.
ALTER TABLE talent.account DROP CONSTRAINT account_type_check,
  ADD CONSTRAINT account_type_check CHECK (type IN ('current', 'savings', 'cash', 'card', 'asset', 'invest', 'loan'));

CREATE TABLE talent.loan (
  space_id              uuid     NOT NULL REFERENCES talent.space,
  account_id            uuid     NOT NULL,
  -- fixed: the same instalment each time. interest: interest, plus the repayment of the rate.
  kind                  text     NOT NULL CHECK (kind IN ('fixed', 'interest')),
  every_months          smallint NOT NULL CHECK (every_months IN (1, 3, 6, 12)),
  first_on              date     NOT NULL CHECK (first_on BETWEEN '1900-01-01' AND '2200-12-31'),
  instalments           smallint CHECK (instalments BETWEEN 1 AND 1200),
  insurance             numeric  NOT NULL DEFAULT 0 CHECK (insurance >= 0 AND insurance < 1e15),
  interest_category_id  uuid,
  insurance_category_id uuid,
  PRIMARY KEY (space_id, account_id),
  CHECK ((kind = 'fixed') = (instalments IS NOT NULL)),
  FOREIGN KEY (space_id, account_id) REFERENCES talent.account ON DELETE CASCADE,
  FOREIGN KEY (space_id, interest_category_id) REFERENCES talent.category ON DELETE SET NULL (interest_category_id),
  FOREIGN KEY (space_id, insurance_category_id) REFERENCES talent.category ON DELETE SET NULL (insurance_category_id)
);

-- The annual rate, in percent, from a day on. repayment: the instalment of a fixed loan (zero: computed),
-- or the capital paid back each time on an interest one.
CREATE TABLE talent.loan_rate (
  space_id   uuid    NOT NULL,
  account_id uuid    NOT NULL,
  from_on    date    NOT NULL CHECK (from_on BETWEEN '1900-01-01' AND '2200-12-31'),
  rate       numeric NOT NULL CHECK (rate >= 0 AND rate <= 100 AND scale(trim_scale(rate)) <= 6),
  repayment  numeric NOT NULL DEFAULT 0 CHECK (repayment >= 0 AND repayment < 1e15),
  PRIMARY KEY (space_id, account_id, from_on),
  FOREIGN KEY (space_id, account_id) REFERENCES talent.loan ON DELETE CASCADE
);

-- The account a loan is paid from, apart from the loan: who does not see that account does not see the
-- row, and saving the loan without seeing it neither removes it nor runs into it. The latest seen wins.
CREATE TABLE talent.loan_payer (
  space_id   uuid        NOT NULL,
  account_id uuid        NOT NULL,
  payer_id   uuid        NOT NULL,
  set_at     timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY (space_id, account_id, payer_id),
  FOREIGN KEY (space_id, account_id) REFERENCES talent.loan ON DELETE CASCADE,
  FOREIGN KEY (space_id, payer_id) REFERENCES talent.account ON DELETE CASCADE
);

-- Which operations of the loan account recorded an instalment. No link to the operations: deleting or
-- undoing one makes the instalment due again, and bringing it back makes it recorded again.
CREATE TABLE talent.loan_record (
  space_id   uuid NOT NULL,
  account_id uuid NOT NULL,
  day        date NOT NULL,
  arrival_id uuid NOT NULL,
  expense_id uuid,
  PRIMARY KEY (space_id, account_id, day),
  FOREIGN KEY (space_id, account_id) REFERENCES talent.loan ON DELETE CASCADE
);

ALTER TABLE talent.loan        ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.loan_rate   ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.loan_payer  ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
ALTER TABLE talent.loan_record ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;

GRANT SELECT, INSERT, DELETE ON talent.loan, talent.loan_rate, talent.loan_payer, talent.loan_record TO talent_app;
GRANT UPDATE (kind, every_months, first_on, instalments, insurance, interest_category_id, insurance_category_id)
  ON talent.loan TO talent_app;
GRANT UPDATE (set_at) ON talent.loan_payer TO talent_app;
GRANT UPDATE (arrival_id, expense_id) ON talent.loan_record TO talent_app;

CREATE POLICY read ON talent.loan FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint)));
CREATE POLICY change ON talent.loan TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(4::smallint)));

CREATE POLICY read ON talent.loan_rate FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint)));
CREATE POLICY change ON talent.loan_rate TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(4::smallint)));

CREATE POLICY read ON talent.loan_payer FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint))
    AND payer_id IN (SELECT talent.accounts_at(2::smallint)));
CREATE POLICY change ON talent.loan_payer TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(4::smallint))
    AND payer_id IN (SELECT talent.accounts_at(2::smallint)));

CREATE POLICY read ON talent.loan_record FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint)));
CREATE POLICY change ON talent.loan_record TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(3::smallint)));

-- Replacing a category moves the loans on to the new one, on every account, hidden ones included. Without
-- a replacement the foreign keys leave none.
-- +goose StatementBegin
CREATE FUNCTION talent.replace_loan_category(p_from uuid, p_to uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := nullif(current_setting('app.space_id', true), '')::uuid;
BEGIN
  IF NOT is_member() THEN
    RAISE EXCEPTION 'not_found' USING ERRCODE = '42501';
  END IF;
  IF NOT EXISTS (SELECT FROM category WHERE space_id = sid AND id = p_to) THEN
    RETURN;
  END IF;
  UPDATE loan SET interest_category_id = p_to WHERE space_id = sid AND interest_category_id = p_from;
  UPDATE loan SET insurance_category_id = p_to WHERE space_id = sid AND insurance_category_id = p_from;
END $$;
-- +goose StatementEnd
REVOKE EXECUTE ON FUNCTION talent.replace_loan_category(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.replace_loan_category(uuid, uuid) TO talent_app;
GRANT SELECT, UPDATE (interest_category_id, insurance_category_id) ON talent.loan TO talent_policy;
ALTER FUNCTION talent.replace_loan_category(uuid, uuid) OWNER TO talent_policy;
