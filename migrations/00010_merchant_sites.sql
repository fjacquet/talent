-- +goose Up

-- The site and logo that a family keeps for a cleaned name, common like its known names. Without a site,
-- the family refused one for good. Without a picture, the site was imported and is yet to be visited.
-- Nothing of a payee that one member alone sees is ever written here.
CREATE TABLE talent.known_site (
  space_id uuid  NOT NULL REFERENCES talent.space,
  -- As internal/ledger.labelKey writes it.
  label    text  NOT NULL CHECK (char_length(label) BETWEEN 1 AND 200),
  site     text  CHECK (char_length(site) <= 253),
  image    bytea CHECK (octet_length(image) <= 262144),
  PRIMARY KEY (space_id, label),
  CHECK (site IS NOT NULL OR image IS NULL)
);

GRANT SELECT, INSERT, DELETE ON talent.known_site TO talent_app;
GRANT UPDATE (site, image) ON talent.known_site TO talent_app;
ALTER TABLE talent.known_site ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
CREATE POLICY member ON talent.known_site TO talent_app
  USING (space_id = nullif(current_setting('app.space_id', true), '')::uuid AND talent.is_member());

-- A refusal of the logo of a payee stays on the payee: a private one says nothing to others.
ALTER TABLE talent.payee ADD COLUMN site_refused boolean NOT NULL DEFAULT false;
GRANT UPDATE (site_refused) ON talent.payee TO talent_app;

-- What the search for logos asks of a category, as categories.yaml marks it: a column, so that a new
-- name changes nothing. Families that exist get it once, by the names they started with.
ALTER TABLE talent.category
  ADD COLUMN shops  boolean NOT NULL DEFAULT false,
  ADD COLUMN people boolean NOT NULL DEFAULT false;
GRANT UPDATE (shops, people) ON talent.category TO talent_app;
-- The owner is bound by the policies too, and none lets it see a row.
ALTER TABLE talent.category NO FORCE ROW LEVEL SECURITY;
UPDATE talent.category SET shops = true
  WHERE name IN ('Courses', 'Alimentation', 'Restaurants', 'Shopping', 'Voiture', 'Transports Publics', 'Transport Privé', 'Abonnements', 'Loisirs', 'Divertissement', 'Activités', 'Sport', 'Vacances', 'Voyages', 'Séjours', 'Mobilier', 'Équipement Maison', 'Animaux', 'Utilités', 'Groceries', 'Food', 'Eating out', 'Car', 'Public transport', 'Private transport', 'Subscriptions', 'Leisure', 'Entertainment', 'Activities', 'Holidays', 'Travel', 'Stays', 'Furniture', 'Home equipment', 'Pets', 'Utilities');
UPDATE talent.category SET people = true
  WHERE name IN ('Salaire', 'Allocations', 'Cadeaux', 'Dons', 'Enfants', 'Épargne', 'Famille', 'Pension', 'Prêts', 'Revenus Locatifs', 'Revenus Professionnels', 'Transferts', 'Virements', 'Salary', 'Allowances', 'Gifts', 'Donations', 'Children', 'Savings', 'Family', 'Loans', 'Rental income', 'Professional income', 'Transfers', 'Bank transfers');
ALTER TABLE talent.category FORCE ROW LEVEL SECURITY;
