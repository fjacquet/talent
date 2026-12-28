-- +goose Up

-- What of its account a goal is given, in the currency of the goal: several goals on one account never
-- count the same money twice. Null: the whole balance for a goal alone, nothing yet for one among several.
ALTER TABLE talent.goal ADD COLUMN set_aside numeric CHECK (set_aside >= 0 AND set_aside < 1e15);
GRANT UPDATE (set_aside) ON talent.goal TO talent_app;
