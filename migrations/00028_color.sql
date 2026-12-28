-- +goose Up
-- The colour of the app, chosen by a person for all their devices.
ALTER TABLE talent.app_user ADD COLUMN color text NOT NULL DEFAULT 'green'
  CHECK (color IN ('green', 'blue', 'plum', 'terracotta', 'slate'));
-- Nothing else of a person can be changed after their sign-up.
GRANT UPDATE (color) ON talent.app_user TO talent_auth;
