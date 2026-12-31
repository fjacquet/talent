-- +goose Up

-- Two operations that a person said are not one transfer: not proposed to them again. The rows go with either
-- operation or with their membership, so purge_space needs no change.
CREATE TABLE talent.transfer_refused (
  space_id uuid NOT NULL,
  user_id  uuid NOT NULL,
  one      uuid NOT NULL,
  two      uuid NOT NULL,
  PRIMARY KEY (space_id, user_id, one, two),
  CHECK (one < two),
  FOREIGN KEY (space_id, one) REFERENCES talent.operation ON DELETE CASCADE,
  FOREIGN KEY (space_id, two) REFERENCES talent.operation ON DELETE CASCADE,
  FOREIGN KEY (space_id, user_id) REFERENCES talent.membership ON DELETE CASCADE
);
CREATE INDEX ON talent.transfer_refused (space_id, one);
CREATE INDEX ON talent.transfer_refused (space_id, two);

ALTER TABLE talent.transfer_refused ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;

GRANT SELECT, INSERT, DELETE ON talent.transfer_refused TO talent_app;

CREATE POLICY own ON talent.transfer_refused TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND user_id = nullif(current_setting('app.user_id', true), '')::uuid AND talent.is_member())
  WITH CHECK (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND user_id = nullif(current_setting('app.user_id', true), '')::uuid
    -- Row-level security hides the operations that the person does not read.
    AND 2 = (SELECT count(*) FROM talent.operation o WHERE o.space_id = transfer_refused.space_id AND o.id IN (one, two)
      AND o.account_id IN (SELECT talent.accounts_at(3::smallint))));
