-- +goose Up

-- What was added to set_aside in the month of raised_on, by hand or by the gesture of a provision, net of
-- what was taken back by hand: that part of a transfer to the account covers no other goal.
ALTER TABLE talent.goal
  ADD COLUMN raised    numeric CHECK (raised >= 0 AND raised < 1e15),
  ADD COLUMN raised_on date;
GRANT UPDATE (raised, raised_on) ON talent.goal TO talent_app;
