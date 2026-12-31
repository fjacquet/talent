-- +goose Up
-- The one currency in which a person sees their situation on the home page, on all their devices; null is each
-- currency by itself.
ALTER TABLE talent.app_user ADD COLUMN situation_currency text REFERENCES talent.currency;
GRANT UPDATE (situation_currency) ON talent.app_user TO talent_auth;
