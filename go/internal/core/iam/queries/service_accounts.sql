-- name: GetServiceAccount :one
SELECT sa.id, sa.name, sa.description, sa.owner_user_id, u.name AS owner_name, sa.status, sa.version, sa.created_at, sa.updated_at
FROM core.service_accounts sa JOIN core.users u ON u.id = sa.owner_user_id WHERE sa.id = @id;

-- name: ListServiceAccountBindingScopes :many
SELECT DISTINCT scope_module, scope_kind, scope_id FROM core.role_bindings
WHERE subject_type = 'service_account' AND (expires_at IS NULL OR expires_at > @now::timestamptz);

-- name: InsertServiceAccount :exec
INSERT INTO core.service_accounts(id, name, description, owner_user_id, status) VALUES (@id, @name, @description, @owner_user_id, 'active');

-- name: ServiceAccountIDByName :one
SELECT id FROM core.service_accounts WHERE lower(name) = lower(@name::text);

-- name: UpdateServiceAccount :execrows
UPDATE core.service_accounts SET name = @name, description = @description, owner_user_id = @owner_user_id, version = version + 1, updated_at = now()
WHERE id = @id AND version = @version;

-- name: LockServiceAccountStatus :one
SELECT status FROM core.service_accounts WHERE id = @id FOR UPDATE;

-- name: DisableServiceAccount :exec
UPDATE core.service_accounts SET status = 'disabled', disable_reason = @reason, version = version + 1, updated_at = now() WHERE id = @id;

-- name: EnableServiceAccount :exec
UPDATE core.service_accounts SET status = 'active', disable_reason = NULL, version = version + 1, updated_at = now() WHERE id = @id;

-- name: ServiceAccountEffectivePerms :many
SELECT DISTINCT rp.permission_code
FROM core.role_bindings rb
JOIN core.role_permissions rp ON rp.role_id = rb.role_id
WHERE rb.subject_type = 'service_account' AND rb.subject_id = @subject_id
  AND (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz);

-- name: GetServiceAccountStatus :one
SELECT status FROM core.service_accounts WHERE id = @id;

-- name: InsertServiceAccountController :exec
-- review2 B3: the user created the service account or minted one of its tokens (EXT3 R2-S2 control relation).
INSERT INTO core.service_account_controllers(service_account_id, user_id, relation) VALUES (@service_account_id, @user_id, @relation)
ON CONFLICT DO NOTHING;
