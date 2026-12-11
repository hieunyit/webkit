-- name: SessionInsert :exec
INSERT INTO core.sessions(id_hash,user_id,state,created_at,last_seen_at,expires_at,ip,user_agent,auth_method,amr,sso_issuer,sso_sid,pending)
VALUES(@id_hash,@user_id,@state,@created_at,@last_seen_at,@expires_at,@ip,@user_agent,@auth_method,@amr,NULLIF(@sso_issuer::text,''),NULLIF(@sso_sid::text,''),@pending);

-- name: SessionGet :one
SELECT id_hash,user_id,state,created_at,last_seen_at,expires_at,ip,user_agent,mfa_attempts,elevated_until,auth_method,amr,sso_issuer,sso_sid,pending
FROM core.sessions WHERE id_hash= @id_hash;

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
