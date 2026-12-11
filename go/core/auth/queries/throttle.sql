-- name: ThrottleHit :one
INSERT INTO core.auth_throttle(scope,key,count,window_start) VALUES(@scope,@key,1,now())
ON CONFLICT (scope,key) DO UPDATE SET
  count = CASE WHEN core.auth_throttle.window_start < now() - make_interval(secs => @window_secs::float8) THEN 1 ELSE core.auth_throttle.count + 1 END,
  window_start = CASE WHEN core.auth_throttle.window_start < now() - make_interval(secs => @window_secs::float8) THEN now() ELSE core.auth_throttle.window_start END
RETURNING count, window_start;

-- name: ThrottleNextAllowed :one
SELECT next_allowed_at FROM core.auth_throttle WHERE scope= @scope AND key= @key AND next_allowed_at > now();

-- name: ThrottleState :one
-- Row presence + remaining delay in one statement, so a successful login only clears a throttle row that exists.
SELECT next_allowed_at FROM core.auth_throttle WHERE scope= @scope AND key= @key;

-- name: ThrottleFail :one
INSERT INTO core.auth_throttle(scope,key,count,window_start) VALUES(@scope,@key,1,now())
ON CONFLICT (scope,key) DO UPDATE SET count = core.auth_throttle.count + 1, window_start = now()
RETURNING count;

-- name: ThrottleSetDelay :exec
UPDATE core.auth_throttle SET next_allowed_at = now() + make_interval(secs => @delay_secs::float8) WHERE scope= @scope AND key= @key;

-- name: ThrottleClear :exec
DELETE FROM core.auth_throttle WHERE scope= @scope AND key= @key;
