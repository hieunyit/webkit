-- name: ThrottleHit :one
INSERT INTO core.auth_throttle(scope,key,count,window_start) VALUES(@scope,@key,1,now())
ON CONFLICT (scope,key) DO UPDATE SET
  count = CASE WHEN core.auth_throttle.window_start < now() - make_interval(secs => @window_secs::float8) THEN 1 ELSE core.auth_throttle.count + 1 END,
  window_start = CASE WHEN core.auth_throttle.window_start < now() - make_interval(secs => @window_secs::float8) THEN now() ELSE core.auth_throttle.window_start END
RETURNING count, window_start;

-- name: ThrottleNextAllowed :one
SELECT next_allowed_at FROM core.auth_throttle WHERE scope= @scope AND key= @key AND next_allowed_at > now();

-- name: ThrottleTake :one
-- Takes one attempt BEFORE the credential is checked: counted and, from threshold on, followed by the delay in the same
-- statement. No row = the delay is running. Parallel attempts queue on the row, so none is checked during a delay; a
-- right credential clears the row.
INSERT INTO core.auth_throttle(scope,key,count,window_start,next_allowed_at)
VALUES(@scope,@key,1,now(), CASE WHEN 1 >= sqlc.arg(threshold)::int THEN now() + make_interval(secs => sqlc.arg(base_secs)::float8) END)
ON CONFLICT (scope,key) DO UPDATE SET
  count = core.auth_throttle.count + 1,
  window_start = now(),
  next_allowed_at = CASE WHEN core.auth_throttle.count + 1 >= sqlc.arg(threshold)::int
    THEN now() + make_interval(secs => LEAST(sqlc.arg(max_secs)::float8, sqlc.arg(base_secs)::float8 * power(2::float8, LEAST((core.auth_throttle.count + 1) - sqlc.arg(threshold)::int, 20)))) END
WHERE core.auth_throttle.next_allowed_at IS NULL OR core.auth_throttle.next_allowed_at <= now()
RETURNING count;

-- name: ThrottleClear :exec
DELETE FROM core.auth_throttle WHERE scope= @scope AND key= @key;

-- name: ThrottleClearHasFactor :one
-- After a right password: clears its throttle and tells whether the user has a confirmed second factor, in one statement
-- (spec 9.2 SQL budget). The factor is read here and not with the user, before the wait for a password slot, so one
-- confirmed meanwhile still counts.
WITH cleared AS (DELETE FROM core.auth_throttle WHERE scope= @scope AND key= @key)
SELECT EXISTS(SELECT 1 FROM core.mfa_factors WHERE user_id= @user_id AND confirmed_at IS NOT NULL);
