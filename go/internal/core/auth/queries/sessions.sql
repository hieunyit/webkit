-- name: SessionInsert :execrows
-- EXTERNAL-7 #2: no session for a user that is not active. The row lock serialises with lock/disable (which update the
-- user, then delete its sessions): either this insert waits and sees the new status, or the delete sees this session.
-- FOR NO KEY UPDATE and not FOR SHARE: the same tx updates last_login_at, and two logins upgrading a share lock deadlock.
-- password_hash (login by password only, else '') is the hash the password was checked against: when a reset or a change
-- replaced it meanwhile, no session. The user row is locked before the credential, the order of a password reset.
WITH u AS MATERIALIZED (
  SELECT id FROM core.users WHERE id= @user_id AND status='active' FOR NO KEY UPDATE
), c AS MATERIALIZED (
  SELECT cr.user_id FROM u JOIN core.credentials cr ON cr.user_id=u.id WHERE cr.password_hash= @password_hash::text FOR SHARE OF cr
)
INSERT INTO core.sessions(id_hash,user_id,state,created_at,last_seen_at,expires_at,ip,user_agent,auth_method,amr,sso_issuer,sso_sid,pending)
SELECT @id_hash::bytea,u.id,@state::text,@created_at::timestamptz,@last_seen_at::timestamptz,@expires_at::timestamptz,@ip::text,@user_agent::text,@auth_method::text,@amr::text[],
  NULLIF(@sso_issuer::text,''),NULLIF(@sso_sid::text,''),@pending::jsonb
FROM u WHERE @password_hash::text='' OR EXISTS(SELECT 1 FROM c);

-- name: SessionGet :one
-- JOINs the owner so the cookie path needs no extra UserIsSuper/GetUserRef query (P2): is_super_admin is read fresh with
-- the session on every request and cached beyond it only by PrincipalCache (reads, 5 s).
SELECT s.id_hash,s.user_id,s.state,s.created_at,s.last_seen_at,s.expires_at,s.ip,s.user_agent,s.mfa_attempts,s.elevated_until,s.auth_method,s.amr,s.sso_issuer,s.sso_sid,s.pending,
  u.name AS user_name, u.email AS user_email, u.is_super_admin AS user_super, u.status AS user_status
FROM core.sessions s JOIN core.users u ON u.id = s.user_id WHERE s.id_hash= @id_hash;

-- name: SessionDelete :execrows
DELETE FROM core.sessions WHERE id_hash= @id_hash;

-- name: SessionTakeMFAAttempt :one
-- Counts the attempt before the code is checked, so N parallel requests cannot share one attempt; no row = no session or
-- no attempt left.
UPDATE core.sessions SET mfa_attempts = mfa_attempts + 1
WHERE id_hash= @id_hash AND state= @state AND mfa_attempts < @max_attempts::int RETURNING mfa_attempts;

-- name: SessionTouch :exec
UPDATE core.sessions SET last_seen_at= @last_seen_at WHERE id_hash= @id_hash;

-- name: SessionDeleteForUser :execrows
DELETE FROM core.sessions WHERE user_id= @user_id AND (sqlc.narg('except')::bytea IS NULL OR id_hash <> sqlc.narg('except'));

-- name: SessionElevate :exec
UPDATE core.sessions SET elevated_until= @until WHERE id_hash= @id_hash;

-- name: SessionMergePending :exec
UPDATE core.sessions SET pending = pending || @patch::jsonb WHERE id_hash= @id_hash;
