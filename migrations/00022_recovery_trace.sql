-- +goose Up

-- A recovery by a link of the operator stays visible in the history of each family of the person: whoever
-- holds the link becomes that person, and reads what only they read. The line holds no more than who and
-- when. The sign-in role reads and writes nothing of the history itself; purge_space takes the line with
-- the rest of the history.
-- +goose StatementBegin
CREATE FUNCTION talent.trace_recovery(p_user uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = talent, pg_temp AS $$
DECLARE
  sid uuid;
  n bigint;
BEGIN
  -- In one order, so that two recoveries never wait for each other.
  FOR sid IN SELECT space_id FROM membership WHERE user_id = p_user ORDER BY space_id LOOP
    UPDATE space SET last_seq = last_seq + 1 WHERE id = sid RETURNING last_seq INTO n;
    INSERT INTO change_log (space_id, seq, object, object_id, action, author)
    VALUES (sid, n, 'recovery', p_user, 'create', p_user);
  END LOOP;
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION talent.trace_recovery(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION talent.trace_recovery(uuid) TO talent_auth;
ALTER FUNCTION talent.trace_recovery(uuid) OWNER TO talent_policy;
