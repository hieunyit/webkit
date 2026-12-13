-- name: IdentityLastLogin :one
-- Latest login of the provider; no row (never used) and a NULL last_login_at both read as "no login yet".
SELECT last_login_at FROM core.identities WHERE provider_id = @provider_id ORDER BY last_login_at DESC NULLS LAST LIMIT 1;

-- name: MappingList :many
SELECT id,provider_id,idp_group,group_id,version FROM core.idp_group_mappings ORDER BY provider_id,idp_group;

-- name: GroupHasSuperAdminBinding :one
SELECT EXISTS(SELECT 1 FROM core.role_bindings rb JOIN core.roles ro ON ro.id=rb.role_id WHERE rb.subject_type='group' AND rb.subject_id = @group_id AND ro.code='super_admin')::boolean;

-- name: MappingInsert :one
INSERT INTO core.idp_group_mappings(provider_id,idp_group,group_id) VALUES(@provider_id,@idp_group,@group_id) RETURNING id;

-- name: MappingVersionForUpdate :one
SELECT version FROM core.idp_group_mappings WHERE id = @id FOR UPDATE;

-- name: MappingDelete :exec
DELETE FROM core.idp_group_mappings WHERE id = @id;

-- name: IdentitiesByUser :many
SELECT id,provider_id,issuer,email_at_link,linked_at,last_login_at,version FROM core.identities WHERE user_id = @user_id ORDER BY linked_at;

-- name: IdentityVersionForUpdate :one
SELECT version FROM core.identities WHERE id = @id AND user_id = @user_id FOR UPDATE;

-- name: IdentityDelete :exec
DELETE FROM core.identities WHERE id = @id AND user_id = @user_id;

-- name: UserHoldsSuperAdmin :one
-- super_admin bound to the user or to one of its groups, whatever the account status (the flag is ScimUserIsSuper).
SELECT EXISTS(
  SELECT 1 FROM core.role_bindings rb JOIN core.roles r ON r.id = rb.role_id
  WHERE r.code = 'super_admin' AND (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)
    AND ((rb.subject_type = 'user' AND rb.subject_id = @user_id)
      OR (rb.subject_type = 'group' AND rb.subject_id IN (SELECT gm.group_id FROM core.group_members gm
        WHERE gm.user_id = @user_id AND (gm.expires_at IS NULL OR gm.expires_at > @now::timestamptz)))))::boolean;

-- name: ScimTokenList :many
SELECT id,name,expires_at,last_used_at,created_at FROM core.scim_tokens WHERE revoked_at IS NULL ORDER BY created_at DESC;

-- name: ScimTokenInsert :one
INSERT INTO core.scim_tokens(name,token_hash,expires_at,created_by) VALUES(@name,@token_hash,@expires_at,@created_by) RETURNING id;

-- name: ScimTokenRevoke :execrows
UPDATE core.scim_tokens SET revoked_at=now() WHERE id = @id AND revoked_at IS NULL;

-- name: ScimTokenTouch :one
UPDATE core.scim_tokens SET last_used_at=now() WHERE token_hash = @token_hash AND revoked_at IS NULL AND expires_at > now() RETURNING id;

-- name: MappingGroupBindingGrants :many
-- EXT H1: active bindings of a group with the permissions of each role (same shape as iam GroupBindingGrants).
SELECT rb.scope_module, rb.scope_kind, rb.scope_id, r.code AS role_code,
       COALESCE(array_agg(rp.permission_code) FILTER (WHERE rp.permission_code IS NOT NULL), '{}')::text[] AS permissions
FROM core.role_bindings rb
JOIN core.roles r ON r.id = rb.role_id
LEFT JOIN core.role_permissions rp ON rp.role_id = r.id
WHERE rb.subject_type = 'group' AND rb.subject_id = @group_id AND (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)
GROUP BY rb.id, r.code;

-- name: UserLinkedAtProvider :one
SELECT EXISTS(SELECT 1 FROM core.identities WHERE user_id = @user_id AND provider_id = @provider_id)::boolean;
