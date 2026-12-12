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

-- name: ListUnusedAPITokens :many
-- IAM-11: live personal and service-account tokens not used since @cutoff (never-used tokens count from created_at).
-- notify_user_id is who acts on it: the user for a personal token, the service account's owner otherwise.
SELECT t.id, t.owner_type, t.owner_id,
  COALESCE(u.name, sa.name, '')::text AS owner_name,
  COALESCE(u.email::text, '')::text AS owner_email,
  COALESCE(CASE WHEN t.owner_type = 'user' THEN t.owner_id ELSE sa.owner_user_id END, t.owner_id)::uuid AS notify_user_id,
  t.name, t.prefix, t.expires_at, t.last_used_at, t.created_at, t.unused_notified_at
FROM core.api_tokens t
LEFT JOIN core.users u ON t.owner_type = 'user' AND u.id = t.owner_id
LEFT JOIN core.service_accounts sa ON t.owner_type = 'service_account' AND sa.id = t.owner_id
WHERE t.revoked_at IS NULL AND t.expires_at > @now::timestamptz
  AND COALESCE(t.last_used_at, t.created_at) < @cutoff::timestamptz
ORDER BY COALESCE(t.last_used_at, t.created_at), t.id;

-- name: MarkAPITokensUnusedNotified :exec
UPDATE core.api_tokens SET unused_notified_at = @now::timestamptz WHERE id = ANY(@ids::uuid[]);

-- name: ListActiveSuperAdminIDs :many
-- Recipients of admin summaries (no row lock, unlike ListActiveSuperAdminsForUpdate).
SELECT u.id FROM core.users u
-- Q1: "flag OR EXISTS(binding)" made Postgres read every user (seq scan, 50k rows) to find a handful of admins; the
-- IN (flag UNION binding) form reads the partial index users_super_admin_idx and the bindings of the super_admin role.
WHERE u.status = 'active' AND u.id IN (
	SELECT su.id FROM core.users su WHERE su.is_super_admin
	UNION
	SELECT rb.subject_id FROM core.role_bindings rb
	JOIN core.roles r ON r.id = rb.role_id
	WHERE rb.subject_type = 'user' AND r.code = 'super_admin'
)
ORDER BY u.id;
