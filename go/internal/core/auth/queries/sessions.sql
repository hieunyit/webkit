-- name: SessionInsert :exec
INSERT INTO core.sessions(id_hash,user_id,state,created_at,last_seen_at,expires_at,ip,user_agent,auth_method,amr,sso_issuer,sso_sid,pending)
VALUES(@id_hash,@user_id,@state,@created_at,@last_seen_at,@expires_at,@ip,@user_agent,@auth_method,@amr,NULLIF(@sso_issuer::text,''),NULLIF(@sso_sid::text,''),@pending);

-- name: SessionGet :one
-- JOINs the owner so the cookie path needs no extra UserIsSuper/GetUserRef query (P2): is_super_admin is read fresh with
-- the session on every request and never cached beyond it.
SELECT s.id_hash,s.user_id,s.state,s.created_at,s.last_seen_at,s.expires_at,s.ip,s.user_agent,s.mfa_attempts,s.elevated_until,s.auth_method,s.amr,s.sso_issuer,s.sso_sid,s.pending,
  u.name AS user_name, u.email AS user_email, u.is_super_admin AS user_super
FROM core.sessions s JOIN core.users u ON u.id = s.user_id WHERE s.id_hash= @id_hash;

-- name: SessionDelete :exec
DELETE FROM core.sessions WHERE id_hash= @id_hash;

-- name: SessionTouch :exec
UPDATE core.sessions SET last_seen_at= @last_seen_at WHERE id_hash= @id_hash;

-- name: SessionDeleteForUser :execrows
DELETE FROM core.sessions WHERE user_id= @user_id AND (sqlc.narg('except')::bytea IS NULL OR id_hash <> sqlc.narg('except'));

-- name: SessionBumpMFAAttempts :one
UPDATE core.sessions SET mfa_attempts = mfa_attempts + 1 WHERE id_hash= @id_hash RETURNING mfa_attempts;

-- name: SessionElevate :exec
UPDATE core.sessions SET elevated_until= @until WHERE id_hash= @id_hash;

-- name: SessionMergePending :exec
UPDATE core.sessions SET pending = pending || @patch::jsonb WHERE id_hash= @id_hash;
