-- +goose Up

-- What a person no longer wants proposed as a schedule: what one account pays one payee. The payments
-- themselves are found on reading. The rows go with their account, their payee or their membership, so
-- purge_space needs no change.
CREATE TABLE talent.regular_ignored (
  space_id   uuid NOT NULL,
  user_id    uuid NOT NULL,
  account_id uuid NOT NULL,
  payee_id   uuid NOT NULL,
  PRIMARY KEY (space_id, user_id, account_id, payee_id),
  FOREIGN KEY (space_id, account_id) REFERENCES talent.account ON DELETE CASCADE,
  FOREIGN KEY (space_id, payee_id) REFERENCES talent.payee ON DELETE CASCADE,
  FOREIGN KEY (space_id, user_id) REFERENCES talent.membership ON DELETE CASCADE
);

ALTER TABLE talent.regular_ignored ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;

GRANT SELECT, INSERT, DELETE ON talent.regular_ignored TO talent_app;

CREATE POLICY own ON talent.regular_ignored TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND user_id = nullif(current_setting('app.user_id', true), '')::uuid
    AND account_id IN (SELECT talent.accounts_at(2::smallint)));
