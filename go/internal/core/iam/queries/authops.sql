-- name: InsertPasswordReset :exec
INSERT INTO core.password_resets(user_id, kind, token_hash, expires_at) VALUES (@user_id, @kind, @token_hash, @expires_at);

-- name: InsertInvitation :exec
INSERT INTO core.invitations(user_id, token_hash, expires_at) VALUES (@user_id, @token_hash, @expires_at);

-- name: DeleteUserMFAFactors :exec
DELETE FROM core.mfa_factors WHERE user_id = @user_id;

-- name: DeleteUserRecoveryCodes :exec
DELETE FROM core.recovery_codes WHERE user_id = @user_id;

-- name: DeleteUserCredentials :exec
DELETE FROM core.credentials WHERE user_id = @user_id;

-- name: DeleteSessionsOfUser :execrows
DELETE FROM core.sessions WHERE user_id = @user_id;

-- name: RevokeOwnerAPITokens :exec
UPDATE core.api_tokens SET revoked_at = now() WHERE owner_type = @owner_type AND owner_id = @owner_id AND revoked_at IS NULL;

-- name: InsertServiceAccountToken :one
INSERT INTO core.api_tokens(owner_type, owner_id, name, token_hash, permissions, scope_module, scope_id, expires_at)
VALUES (@owner_type, @owner_id, @name, @token_hash, @permissions, NULLIF(@scope_module::text, ''), @scope_id, @expires_at)
RETURNING id, created_at;

-- name: ListServiceAccountTokens :many
SELECT id, owner_type, owner_id, name, permissions, COALESCE(scope_module,'')::text AS scope_module, scope_id, expires_at, last_used_at, created_at
FROM core.api_tokens
WHERE owner_type = 'service_account' AND owner_id = @owner_id AND revoked_at IS NULL AND expires_at > @now::timestamptz
ORDER BY created_at DESC;

-- name: RevokeServiceAccountToken :execrows
UPDATE core.api_tokens SET revoked_at = now() WHERE id = @id AND owner_type = 'service_account' AND owner_id = @owner_id AND revoked_at IS NULL;
