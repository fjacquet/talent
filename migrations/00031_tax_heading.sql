-- +goose Up
-- Where the lines of a category go in the tax file, as the family chose; absent: what is proposed.
ALTER TABLE talent.category ADD COLUMN tax text
  CHECK (tax IN ('interest', 'health', 'insurance', 'donation', 'training', 'childcare', 'none'));
GRANT UPDATE (tax) ON talent.category TO talent_app;
