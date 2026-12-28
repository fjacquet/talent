-- +goose Up

-- A provision is a goal that comes back every every_months months: it counts only what was set aside
-- for it, none when null. due_anchor is the date as it was chosen, so that a 31st stays one after a
-- short month. set_on is the day of the last month's effort, taken once a month. previous holds what
-- the last « paid » or « set aside » changed, for its undo; any other write empties it.
ALTER TABLE talent.goal
  ADD COLUMN every_months smallint CHECK (every_months BETWEEN 1 AND 120),
  ADD COLUMN due_anchor   date,
  ADD COLUMN set_on       date,
  ADD COLUMN version      integer NOT NULL DEFAULT 1,
  ADD COLUMN previous     jsonb,
  ADD CONSTRAINT goal_comes_back_on_a_date CHECK (every_months IS NULL OR due IS NOT NULL);
GRANT UPDATE (every_months, due_anchor, set_on, version, previous) ON talent.goal TO talent_app;
