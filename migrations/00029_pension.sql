-- +goose Up
-- A pension account (2nd pillar or 3a) is marked, and left out of the total of everyone who has not
-- put it there on purpose.
ALTER TABLE talent.account ADD COLUMN pension text CHECK (pension IN ('2', '3a'));
GRANT UPDATE (pension) ON talent.account TO talent_app;
-- Null is "as the mark says": in the total unless the account is marked.
ALTER TABLE talent.account_view ALTER COLUMN in_total DROP NOT NULL, ALTER COLUMN in_total DROP DEFAULT;
-- "True" was the default, not a choice: it becomes null. Rewriting the column reaches every row, where
-- an UPDATE by the owner would pass none of the forced row-level security.
ALTER TABLE talent.account_view ALTER COLUMN in_total TYPE boolean USING nullif(in_total, true);

