-- name: ProfileGet :one
SELECT u.id, u.email, u.name, u.status, u.locale, u.is_super_admin, u.version, u.last_login_at, u.disable_at, u.created_at, u.updated_at,
       EXISTS(SELECT 1 FROM core.mfa_factors f WHERE f.user_id = u.id AND f.confirmed_at IS NOT NULL) AS is_mfa_enrolled
FROM core.users u WHERE u.id = @id;

-- name: ProfileUpdate :execrows
UPDATE core.users SET name = @name, locale = @locale, version=version+1, updated_at=now() WHERE id = @id AND version = @version;

-- name: PreferencesGetOrCreate :one
INSERT INTO core.user_preferences(user_id) VALUES(@user_id) ON CONFLICT (user_id) DO UPDATE SET user_id=EXCLUDED.user_id RETURNING data,version,updated_at;

-- name: PreferencesUpdate :execrows
UPDATE core.user_preferences SET data = @data, version=version+1, updated_at=now() WHERE user_id = @user_id AND version = @version;

-- name: SessionCountActive :one
SELECT count(*) FROM core.sessions WHERE user_id = @user_id AND state='active' AND expires_at>now();

-- name: SessionRevokeByPublicID :execrows
DELETE FROM core.sessions WHERE user_id = @user_id AND substring(id_hash from 1 for 16) = @public_id::bytea;

-- name: LoginEventCount30d :one
SELECT count(*) FROM core.login_events WHERE user_id = @user_id AND at > now() - interval '30 days';

-- name: IdentitiesByUser :many
SELECT id,provider_id,issuer,email_at_link,linked_at,last_login_at FROM core.identities WHERE user_id = @user_id ORDER BY linked_at;
