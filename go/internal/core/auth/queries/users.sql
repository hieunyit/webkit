-- name: UserByEmail :one
SELECT u.id,u.email,u.name,u.status,u.is_super_admin,c.password_hash FROM core.users u LEFT JOIN core.credentials c ON c.user_id=u.id WHERE u.email= @email;

-- name: UserByID :one
SELECT u.id,u.email,u.name,u.status,u.is_super_admin,c.password_hash FROM core.users u LEFT JOIN core.credentials c ON c.user_id=u.id WHERE u.id= @id;

-- name: UserIsSuper :one
SELECT is_super_admin FROM core.users WHERE id= @id;

-- name: UserEmailName :one
SELECT email,name FROM core.users WHERE id= @id;

-- name: SuperAdminEmails :many
SELECT email FROM core.users WHERE is_super_admin AND status='active';

-- name: UserEmailExists :one
SELECT EXISTS(SELECT 1 FROM core.users WHERE email= @email);

-- name: UserLockStatus :one
-- Lock order everywhere: the user row first, then its sessions, tokens and factors.
SELECT status FROM core.users WHERE id= @id FOR NO KEY UPDATE;

-- name: UserActivate :execrows
UPDATE core.users SET status='active', name=CASE WHEN @name::text<>'' THEN @name::text ELSE name END, version=version+1, updated_at=now() WHERE id= @id AND status='invited';

-- name: UserSetEmail :exec
UPDATE core.users SET email= @email, version=version+1, updated_at=now() WHERE id= @id;

-- name: LoginEventInsert :exec
INSERT INTO core.login_events(user_id,ip,user_agent,method) VALUES(@user_id,@ip,@user_agent,@method);

-- name: LoginRecord :one
-- One round trip for a completed login (spec 9.2 SQL budget): last_login_at, login history, known-device upsert.
-- known = devices the user had before; fresh = fingerprints first seen now (AUTH-12 unknown-device alert).
WITH touch AS (
  UPDATE core.users u SET last_login_at=now() WHERE u.id= @user_id
), ev AS (
  INSERT INTO core.login_events(user_id,ip,user_agent,method) VALUES(@user_id, @ip, @user_agent, @method)
), prev AS (
  SELECT count(*) AS n FROM core.known_devices WHERE user_id= @user_id
), dev AS (
  INSERT INTO core.known_devices(user_id,fingerprint) SELECT @user_id, unnest(@fingerprints::bytea[])
  ON CONFLICT (user_id,fingerprint) DO UPDATE SET last_seen=now()
  RETURNING (xmax = 0) AS inserted
)
SELECT (SELECT n FROM prev)::bigint AS known, (SELECT count(*) FROM dev WHERE inserted)::bigint AS fresh;

-- name: CredentialUpsert :exec
INSERT INTO core.credentials(user_id,password_hash) VALUES(@user_id,@password_hash) ON CONFLICT (user_id) DO UPDATE SET password_hash= @password_hash, password_changed_at=now();

-- name: CredentialReplace :execrows
-- Password change: only over the hash the current password was checked against. A reset that ran meanwhile wins.
UPDATE core.credentials SET password_hash= @password_hash, password_changed_at=now() WHERE user_id= @user_id AND password_hash= @old_hash;

-- name: CredentialDelete :exec
DELETE FROM core.credentials WHERE user_id= @user_id;
