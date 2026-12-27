-- +goose Up

-- The lists are those of api/openapi.yaml.
ALTER TABLE talent.category
  ADD COLUMN icon text NOT NULL DEFAULT 'tag' CHECK (icon IN ('tag', 'shopping-basket', 'utensils', 'house',
    'key-round', 'zap', 'train-front', 'car', 'heart-pulse', 'shield', 'clapperboard', 'plane', 'landmark', 'receipt',
    'gift', 'briefcase', 'coins', 'piggy-bank', 'shirt', 'baby', 'book-open', 'paw-print', 'dumbbell', 'wrench', 'phone')),
  ADD COLUMN color text NOT NULL DEFAULT 'slate' CHECK (color IN ('slate', 'green', 'blue', 'amber', 'indigo', 'red',
    'purple', 'pink', 'teal', 'orange'));
GRANT UPDATE (icon, color) ON talent.category TO talent_app;

-- The logo of an account or of a payee: a small PNG that the server drew. A new one has a new id, so
-- that a browser may keep an image for ever. It is no part of the books and leaves no history.
CREATE TABLE talent.logo (
  space_id   uuid  NOT NULL REFERENCES talent.space,
  id         uuid  NOT NULL,
  account_id uuid,
  payee_id   uuid,
  -- Where it was found; none for an image that was sent.
  site       text,
  image      bytea NOT NULL CHECK (octet_length(image) <= 262144),
  PRIMARY KEY (space_id, id),
  UNIQUE (space_id, account_id),
  UNIQUE (space_id, payee_id),
  FOREIGN KEY (space_id, account_id) REFERENCES talent.account ON DELETE CASCADE,
  FOREIGN KEY (space_id, payee_id) REFERENCES talent.payee ON DELETE CASCADE,
  CHECK ((account_id IS NULL) <> (payee_id IS NULL))
);

GRANT SELECT, INSERT, DELETE ON talent.logo TO talent_app;
GRANT UPDATE (id, site, image) ON talent.logo TO talent_app;
ALTER TABLE talent.logo ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;

-- A logo is read with what carries it, and changed by who may change its name: the holders of an
-- account, whoever sees a payee. The policies of payee apply to the subquery.
CREATE POLICY read ON talent.logo FOR SELECT TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND (account_id IN (SELECT talent.accounts_at(1::smallint))
      OR EXISTS (SELECT FROM talent.payee p WHERE p.space_id = logo.space_id AND p.id = logo.payee_id)));
CREATE POLICY change ON talent.logo TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid
    AND (account_id IN (SELECT talent.accounts_at(4::smallint))
      OR EXISTS (SELECT FROM talent.payee p WHERE p.space_id = logo.space_id AND p.id = logo.payee_id)));
