-- +goose Up

-- The kind of file a line was read from: its format, and for a mapped CSV its layout. A later file of
-- another one shares no fingerprint with the line, so an import asks before it adds the same movement.
-- On the line, because an import itself is seen by its author alone.
ALTER TABLE talent.bank_line ADD COLUMN source text NOT NULL DEFAULT '';

CREATE INDEX ON talent.change_log (space_id, undoes) WHERE undoes IS NOT NULL;

-- The same choice as in 00003, one action after the other from the latest. As one query it checked
-- every row of every action before it took the latest, which an import of thousands of operations
-- does not allow.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION talent.last_undoable(p_before bigint) RETURNS bigint
LANGUAGE plpgsql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid := nullif(current_setting('app.space_id', true), '')::uuid;
  uid uuid := nullif(current_setting('app.user_id', true), '')::uuid;
  n bigint;
BEGIN
  IF NOT is_member() THEN
    RETURN NULL;
  END IF;
  FOR n IN SELECT DISTINCT c.seq FROM change_log c
    WHERE c.space_id = sid AND c.author = uid AND c.object = 'operation' AND c.undoes IS NULL
      AND (p_before IS NULL OR c.seq < p_before)
    ORDER BY c.seq DESC
  LOOP
    IF NOT EXISTS (SELECT FROM change_log u WHERE u.space_id = sid AND u.undoes = n AND u.author = uid)
      AND NOT EXISTS (SELECT FROM change_log x
        WHERE x.space_id = sid AND x.seq = n AND x.account_id NOT IN (SELECT accounts_at(3::smallint)))
      AND NOT EXISTS (SELECT FROM change_log x
        CROSS JOIN LATERAL (SELECT l.account_id, l.after FROM change_log l
          WHERE l.space_id = x.space_id AND l.object = 'operation' AND l.object_id = x.object_id
          ORDER BY l.seq DESC, l.after IS NULL LIMIT 1) latest
        WHERE x.space_id = sid AND x.seq = n AND x.author = uid AND x.object = 'operation' AND latest.after IS NULL
          AND NOT EXISTS (SELECT FROM account a WHERE a.space_id = sid AND a.id = latest.account_id))
      AND NOT EXISTS (SELECT FROM change_log x
        JOIN change_log l ON l.space_id = x.space_id AND l.object = 'operation' AND l.object_id = x.object_id
          AND l.seq >= x.seq AND l.undoes IS NULL
        CROSS JOIN LATERAL jsonb_array_elements(l.before -> 'splits') line
        WHERE x.space_id = sid AND x.seq = n AND x.author = uid AND x.object = 'operation'
          AND line ->> 'category_id' IS NOT NULL
          AND NOT EXISTS (SELECT FROM category g WHERE g.space_id = sid AND g.id = (line ->> 'category_id')::uuid)
          AND NOT EXISTS (SELECT FROM change_log u
            WHERE u.space_id = l.space_id AND u.undoes = l.seq AND u.author = l.author))
    THEN
      RETURN n;
    END IF;
  END LOOP;
  RETURN NULL;
END $$;
-- +goose StatementEnd
