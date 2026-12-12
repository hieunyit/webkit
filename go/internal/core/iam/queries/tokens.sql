-- name: ListUserAPITokenMeta :many
-- Metadata only: token_hash is never selected.
SELECT id, name, prefix, permissions, COALESCE(scope_module,'')::text AS scope_module, scope_id, expires_at, last_used_at, created_at, version
FROM core.api_tokens
WHERE owner_type = 'user' AND owner_id = @user_id AND revoked_at IS NULL AND expires_at > @now
ORDER BY created_at DESC, id;

-- name: LockUserAPIToken :one
SELECT version, name FROM core.api_tokens
WHERE id = @id AND owner_type = 'user' AND owner_id = @user_id AND revoked_at IS NULL
FOR UPDATE;

-- name: RevokeUserAPIToken :execrows
UPDATE core.api_tokens SET revoked_at = @now, version = version + 1
WHERE id = @id AND owner_type = 'user' AND owner_id = @user_id AND revoked_at IS NULL;
