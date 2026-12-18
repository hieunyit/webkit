-- name: UpsertSystemRole :one
INSERT INTO core.roles(id, code, name, description, is_system)
VALUES (@id, @code, @name, @description, true)
ON CONFLICT (code) DO UPDATE SET is_system = true
RETURNING id;

-- name: UpsertPermission :exec
INSERT INTO core.permissions(code, description, module, is_global_only, default_roles, updated_at)
VALUES (@code, @description, @module, @is_global_only, @default_roles, now())
ON CONFLICT (code) DO UPDATE
SET description = EXCLUDED.description,
    module = EXCLUDED.module,
    is_global_only = EXCLUDED.is_global_only,
    default_roles = EXCLUDED.default_roles,
    updated_at = now()
WHERE (core.permissions.description, core.permissions.module, core.permissions.is_global_only, core.permissions.default_roles)
      IS DISTINCT FROM (EXCLUDED.description, EXCLUDED.module, EXCLUDED.is_global_only, EXCLUDED.default_roles);

-- name: ListPermissionDefaults :many
SELECT code, is_global_only, default_roles FROM core.permissions;

-- name: ClearRolePermissions :exec
DELETE FROM core.role_permissions WHERE role_id = @role_id;

-- name: GrantRolePermission :exec
INSERT INTO core.role_permissions(role_id, permission_code) VALUES (@role_id, @permission_code)
ON CONFLICT DO NOTHING;

-- name: InsertRolePermission :exec
INSERT INTO core.role_permissions(role_id, permission_code) VALUES (@role_id, @permission_code);

-- name: UserHasGlobalPerm :one
SELECT EXISTS (
	SELECT 1
	FROM core.role_bindings rb
	JOIN core.roles r ON r.id = rb.role_id
	LEFT JOIN core.role_permissions rp ON rp.role_id = r.id AND rp.permission_code = @perm::text
	WHERE (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)
	  AND rb.scope_id IS NULL
	  AND (r.code = 'super_admin' OR rp.permission_code IS NOT NULL)
	  AND (
	      (rb.subject_type = 'user' AND rb.subject_id = @user_id::uuid)
	      OR (rb.subject_type = 'group' AND rb.subject_id IN (
	          SELECT gm.group_id FROM core.group_members gm
	          WHERE gm.user_id = @user_id::uuid AND (gm.expires_at IS NULL OR gm.expires_at > @now::timestamptz)
	      ))
	  )
) AS allowed;

-- name: UserHasPermInScopes :one
SELECT EXISTS (
	SELECT 1
	FROM core.role_bindings rb
	JOIN core.roles r ON r.id = rb.role_id
	LEFT JOIN core.role_permissions rp ON rp.role_id = r.id AND rp.permission_code = @perm::text
	WHERE (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)
	  AND (r.code = 'super_admin' OR rp.permission_code IS NOT NULL)
	  AND (
	      rb.scope_id IS NULL
	      OR (rb.scope_module = @scope_module::text AND rb.scope_id = ANY(@scope_ids::uuid[]))
	  )
	  AND (
	      (rb.subject_type = 'user' AND rb.subject_id = @user_id::uuid)
	      OR (rb.subject_type = 'group' AND rb.subject_id IN (
	          SELECT gm.group_id FROM core.group_members gm
	          WHERE gm.user_id = @user_id::uuid AND (gm.expires_at IS NULL OR gm.expires_at > @now::timestamptz)
	      ))
	  )
) AS allowed;

-- name: SubjectHasGlobalPerm :one
SELECT EXISTS (
	SELECT 1
	FROM core.role_bindings rb
	JOIN core.roles r ON r.id = rb.role_id
	JOIN core.role_permissions rp ON rp.role_id = r.id AND rp.permission_code = @perm::text
	WHERE rb.subject_type = @subject_type::text AND rb.subject_id = @subject_id::uuid
	  AND (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)
	  AND rb.scope_id IS NULL
) AS allowed;

-- name: SubjectHasPermInScopes :one
SELECT EXISTS (
	SELECT 1
	FROM core.role_bindings rb
	JOIN core.roles r ON r.id = rb.role_id
	JOIN core.role_permissions rp ON rp.role_id = r.id AND rp.permission_code = @perm::text
	WHERE rb.subject_type = @subject_type::text AND rb.subject_id = @subject_id::uuid
	  AND (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)
	  AND (
	      rb.scope_id IS NULL
	      OR (rb.scope_module = @scope_module::text AND rb.scope_id = ANY(@scope_ids::uuid[]))
	  )
) AS allowed;

-- name: UserScopeIDs :many
SELECT DISTINCT rb.scope_id::uuid AS scope_id
FROM core.role_bindings rb
JOIN core.roles r ON r.id = rb.role_id
LEFT JOIN core.role_permissions rp ON rp.role_id = r.id AND rp.permission_code = @perm::text
WHERE (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)
  AND rb.scope_id IS NOT NULL
  AND (r.code = 'super_admin' OR rp.permission_code IS NOT NULL)
  AND ((@scope_module::text <> '' AND rb.scope_module = @scope_module::text) OR (@scope_module::text = '' AND rb.scope_kind = @scope_kind::text))
  AND (
      (rb.subject_type = 'user' AND rb.subject_id = @user_id::uuid)
      OR (rb.subject_type = 'group' AND rb.subject_id IN (
          SELECT gm.group_id FROM core.group_members gm
          WHERE gm.user_id = @user_id::uuid AND (gm.expires_at IS NULL OR gm.expires_at > @now::timestamptz)
      ))
  );

-- name: SubjectScopeIDs :many
SELECT DISTINCT rb.scope_id::uuid AS scope_id
FROM core.role_bindings rb
JOIN core.roles r ON r.id = rb.role_id
JOIN core.role_permissions rp ON rp.role_id = r.id AND rp.permission_code = @perm::text
WHERE rb.subject_type = @subject_type::text AND rb.subject_id = @subject_id::uuid
  AND (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)
  AND rb.scope_id IS NOT NULL
  AND ((@scope_module::text <> '' AND rb.scope_module = @scope_module::text) OR (@scope_module::text = '' AND rb.scope_kind = @scope_kind::text));

-- name: UserHasPermAnywhere :one
SELECT EXISTS (
	SELECT 1
	FROM core.role_bindings rb
	JOIN core.roles r ON r.id = rb.role_id
	LEFT JOIN core.role_permissions rp ON rp.role_id = r.id AND rp.permission_code = @perm::text
	WHERE (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)
	  AND (r.code = 'super_admin' OR rp.permission_code IS NOT NULL)
	  AND (
	      (rb.subject_type = 'user' AND rb.subject_id = @user_id::uuid)
	      OR (rb.subject_type = 'group' AND rb.subject_id IN (
	          SELECT gm.group_id FROM core.group_members gm
	          WHERE gm.user_id = @user_id::uuid AND (gm.expires_at IS NULL OR gm.expires_at > @now::timestamptz)
	      ))
	  )
) AS allowed;

-- name: SubjectHasPermAnywhere :one
SELECT EXISTS (
	SELECT 1
	FROM core.role_bindings rb
	JOIN core.roles r ON r.id = rb.role_id
	JOIN core.role_permissions rp ON rp.role_id = r.id AND rp.permission_code = @perm::text
	WHERE rb.subject_type = @subject_type::text AND rb.subject_id = @subject_id::uuid
	  AND (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)
) AS allowed;

-- name: UserIsAdmin :one
SELECT EXISTS (
	SELECT 1
	FROM core.role_bindings rb
	JOIN core.roles r ON r.id = rb.role_id
	LEFT JOIN core.role_permissions rp ON rp.role_id = r.id
	LEFT JOIN core.permissions p ON p.code = rp.permission_code
	WHERE (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)
	  AND (r.code = 'super_admin' OR p.is_global_only = true)
	  AND (
	      (rb.subject_type = 'user' AND rb.subject_id = @user_id::uuid)
	      OR (rb.subject_type = 'group' AND rb.subject_id IN (
	          SELECT gm.group_id FROM core.group_members gm
	          WHERE gm.user_id = @user_id::uuid AND (gm.expires_at IS NULL OR gm.expires_at > @now::timestamptz)
	      ))
	  )
) AS is_admin;

-- name: UserEffectiveGrants :many
SELECT rb.id AS binding_id, r.id AS role_id, COALESCE(r.code,'')::text AS role_code, r.name AS role_name, r.is_system,
       rb.scope_module, rb.scope_kind, rb.scope_id,
       rb.expires_at AS binding_expires_at, rb.subject_type,
       g.id AS group_id, COALESCE(g.name,'')::text AS group_name, gm.expires_at AS member_expires_at,
       COALESCE(array_agg(DISTINCT rp.permission_code) FILTER (WHERE rp.permission_code IS NOT NULL), '{}')::text[] AS permissions
FROM core.role_bindings rb
JOIN core.roles r ON r.id = rb.role_id
LEFT JOIN core.role_permissions rp ON rp.role_id = r.id
LEFT JOIN core.groups g ON rb.subject_type = 'group' AND g.id = rb.subject_id
LEFT JOIN core.group_members gm ON rb.subject_type = 'group' AND gm.group_id = rb.subject_id AND gm.user_id = @user_id::uuid
WHERE (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)
  AND (
      (rb.subject_type = 'user' AND rb.subject_id = @user_id::uuid)
      OR (rb.subject_type = 'group' AND gm.user_id = @user_id::uuid AND (gm.expires_at IS NULL OR gm.expires_at > @now::timestamptz))
  )
  AND (
      @scoped::boolean = false
      OR rb.scope_id IS NULL
      OR (rb.scope_module = @scope_module::text AND rb.scope_id = ANY(@scope_ids::uuid[]))
  )
  AND (@restricted::boolean = false OR rb.scope_id = ANY(@visible_ids::uuid[]))
GROUP BY rb.id, r.id, r.code, r.name, r.is_system, rb.scope_module, rb.scope_kind, rb.scope_id,
         rb.expires_at, rb.subject_type, g.id, g.name, gm.expires_at
ORDER BY r.is_system DESC, r.name, rb.created_at;

-- name: SubjectEffectiveGrants :many
SELECT rb.id AS binding_id, r.id AS role_id, COALESCE(r.code,'')::text AS role_code, r.name AS role_name, r.is_system,
       rb.scope_module, rb.scope_kind, rb.scope_id,
       rb.expires_at AS binding_expires_at, rb.subject_type,
       COALESCE(array_agg(DISTINCT rp.permission_code) FILTER (WHERE rp.permission_code IS NOT NULL), '{}')::text[] AS permissions
FROM core.role_bindings rb
JOIN core.roles r ON r.id = rb.role_id
LEFT JOIN core.role_permissions rp ON rp.role_id = r.id
WHERE rb.subject_type = @subject_type::text AND rb.subject_id = @subject_id::uuid
  AND (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)
  AND (
      @scoped::boolean = false
      OR rb.scope_id IS NULL
      OR (rb.scope_module = @scope_module::text AND rb.scope_id = ANY(@scope_ids::uuid[]))
  )
  AND (@restricted::boolean = false OR rb.scope_id = ANY(@visible_ids::uuid[]))
GROUP BY rb.id, r.id, r.code, r.name, r.is_system, rb.scope_module, rb.scope_kind, rb.scope_id,
         rb.expires_at, rb.subject_type
ORDER BY r.is_system DESC, r.name, rb.created_at;

-- name: CountHiddenEffectiveGrants :one
-- M4 (RBAC-06/SEC-09): grants of the effective-permissions list (same subject, expiry and ?scope= filter as
-- UserEffectiveGrants / SubjectEffectiveGrants) that lie outside the caller's visible scopes; counted, never named.
-- A user's grants include those of the groups it is an active member of.
SELECT count(DISTINCT rb.id)::bigint FROM core.role_bindings rb
WHERE (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)
  AND (
      (rb.subject_type = @subject_type::text AND rb.subject_id = @subject_id::uuid)
      OR (@subject_type::text = 'user' AND rb.subject_type = 'group' AND rb.subject_id IN (
          SELECT gm.group_id FROM core.group_members gm
          WHERE gm.user_id = @subject_id::uuid AND (gm.expires_at IS NULL OR gm.expires_at > @now::timestamptz)))
  )
  AND (
      @scoped::boolean = false
      OR rb.scope_id IS NULL
      OR (rb.scope_module = @scope_module::text AND rb.scope_id = ANY(@scope_ids::uuid[]))
  )
  AND NOT COALESCE(rb.scope_id = ANY(@visible_ids::uuid[]), FALSE);

-- name: DeleteScopeBindings :execrows
DELETE FROM core.role_bindings
WHERE scope_module = @scope_module AND scope_kind = @scope_kind AND scope_id = @scope_id;

-- name: GetRole :one
SELECT r.id, COALESCE(r.code,'')::text AS code, r.name, r.description, r.is_system, r.version, r.created_at, r.updated_at,
       COALESCE(array_agg(rp.permission_code ORDER BY rp.permission_code) FILTER (WHERE rp.permission_code IS NOT NULL), '{}')::text[] AS permissions
FROM core.roles r
LEFT JOIN core.role_permissions rp ON rp.role_id = r.id
WHERE r.id = @id
GROUP BY r.id;

-- name: ExistingPermissionCodes :many
SELECT code FROM core.permissions WHERE code = ANY(@codes::text[]);

-- name: InsertCustomRole :exec
INSERT INTO core.roles(id, name, description, is_system) VALUES (@id, @name, @description, false);

-- name: RoleIDByName :one
SELECT id FROM core.roles WHERE lower(name) = lower(@name::text);

-- name: CountActiveRoleBindings :one
SELECT count(*) FROM core.role_bindings WHERE role_id = @role_id AND (expires_at IS NULL OR expires_at > @now::timestamptz);

-- name: CountRoleUsers :one
SELECT count(DISTINCT uid) FROM (
	SELECT b.subject_id AS uid FROM core.role_bindings b WHERE b.role_id = @role_id AND b.subject_type = 'user' AND (b.expires_at IS NULL OR b.expires_at > @now::timestamptz)
	UNION
	SELECT gm.user_id AS uid FROM core.role_bindings rb
	JOIN core.group_members gm ON gm.group_id = rb.subject_id
	WHERE rb.role_id = @role_id AND rb.subject_type = 'group'
	  AND (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)
	  AND (gm.expires_at IS NULL OR gm.expires_at > @now::timestamptz)
) t;

-- name: UpdateCustomRole :execrows
UPDATE core.roles SET name = @name, description = @description, version = version + 1, updated_at = now()
WHERE id = @id AND version = @version AND is_system = false;

-- name: LockRole :one
SELECT name, is_system, version FROM core.roles WHERE id = @id FOR UPDATE;

-- name: CountRoleBindings :one
SELECT count(*) FROM core.role_bindings WHERE role_id = @role_id;

-- name: DeleteRole :exec
DELETE FROM core.roles WHERE id = @id;

-- name: GetBinding :one
SELECT rb.id, rb.subject_type, rb.subject_id, rb.role_id, rb.scope_module, rb.scope_kind, rb.scope_id,
       rb.expires_at, rb.version, rb.created_by, rb.created_at, COALESCE(r.code,'')::text AS role_code
FROM core.role_bindings rb
JOIN core.roles r ON r.id = rb.role_id
WHERE rb.id = @id;

-- name: ScopeMembersWithPerm :many
SELECT DISTINCT rb.scope_id::uuid AS scope_id FROM core.role_bindings rb
JOIN core.role_permissions rp ON rp.role_id = rb.role_id AND rp.permission_code = 'member:manage'
WHERE rb.scope_id IS NOT NULL AND (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)
  AND ((rb.subject_type = 'user' AND rb.subject_id = @user_id::uuid)
       OR (rb.subject_type = 'group' AND rb.subject_id IN (
           SELECT group_id FROM core.group_members WHERE user_id = @user_id::uuid AND (expires_at IS NULL OR expires_at > @now::timestamptz))));

-- name: RoleHasGlobalOnlyPerm :one
SELECT EXISTS(
	SELECT 1 FROM core.role_permissions rp
	JOIN core.permissions p ON p.code = rp.permission_code
	WHERE rp.role_id = @role_id AND p.is_global_only = true
) AS has_global_only;

-- name: InsertBinding :exec
INSERT INTO core.role_bindings(id, subject_type, subject_id, role_id, scope_module, scope_kind, scope_id, expires_at, created_by)
VALUES (@id, @subject_type, @subject_id, @role_id, @scope_module, @scope_kind, @scope_id, @expires_at, @created_by);

-- name: FindDuplicateBinding :one
SELECT id FROM core.role_bindings
WHERE subject_type = @subject_type AND subject_id = @subject_id AND role_id = @role_id
  AND COALESCE(scope_module,'') = COALESCE(sqlc.narg(scope_module)::text,'')
  AND COALESCE(scope_kind,'') = COALESCE(sqlc.narg(scope_kind)::text,'')
  AND COALESCE(scope_id,'00000000-0000-0000-0000-000000000000'::uuid) = COALESCE(sqlc.narg(scope_id)::uuid,'00000000-0000-0000-0000-000000000000'::uuid);

-- name: SetSuperAdminFlag :exec
UPDATE core.users SET is_super_admin = @is_super_admin, version = version + 1, updated_at = now() WHERE id = @id;

-- name: DeleteUserSessions :exec
DELETE FROM core.sessions WHERE user_id = @user_id;

-- name: DeleteGroupMemberSessions :exec
DELETE FROM core.sessions WHERE user_id IN (
	SELECT gm.user_id FROM core.group_members gm WHERE gm.group_id = @group_id AND (gm.expires_at IS NULL OR gm.expires_at > @now::timestamptz));

-- name: UpdateBindingExpiry :execrows
UPDATE core.role_bindings SET expires_at = @expires_at, version = version + 1, updated_at = now() WHERE id = @id AND version = @version;

-- name: LockActiveSuperAdmins :many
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
ORDER BY u.id FOR UPDATE OF u;

-- name: DeleteBinding :execrows
DELETE FROM core.role_bindings WHERE id = @id;

-- name: UserSubjectExists :one
SELECT EXISTS(SELECT 1 FROM core.users WHERE id = @id AND status <> 'disabled') AS ok;

-- name: GroupSubjectExists :one
SELECT EXISTS(SELECT 1 FROM core.groups WHERE id = @id) AS ok;

-- name: ServiceAccountSubjectExists :one
SELECT EXISTS(SELECT 1 FROM core.service_accounts WHERE id = @id) AS ok;

-- name: RoleBoundToSubject :one
-- EXT C1: is this role currently granted to the subject, directly or (for a user) through an active group membership?
SELECT EXISTS(
	SELECT 1 FROM core.role_bindings rb
	WHERE rb.role_id = @role_id AND (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)
	  AND ((rb.subject_type = @subject_type::text AND rb.subject_id = @subject_id::uuid)
	       OR (@subject_type::text = 'user' AND rb.subject_type = 'group' AND rb.subject_id IN (
	           SELECT gm.group_id FROM core.group_members gm
	           WHERE gm.user_id = @subject_id::uuid AND (gm.expires_at IS NULL OR gm.expires_at > @now::timestamptz))))
) AS bound;

-- name: RoleHasScopedBinding :one
SELECT EXISTS(SELECT 1 FROM core.role_bindings WHERE role_id = @role_id AND scope_id IS NOT NULL) AS scoped;

-- name: PermissionsGlobalOnly :many
SELECT code FROM core.permissions WHERE code = ANY(@codes::text[]) AND is_global_only = true;

-- name: UserInGroup :one
-- EXT2 R2-S2: active membership of the caller in the subject group of a binding.
SELECT EXISTS(SELECT 1 FROM core.group_members
              WHERE group_id = @group_id AND user_id = @user_id AND (expires_at IS NULL OR expires_at > @now::timestamptz))::boolean;

-- name: DeleteSessionsOfRoleHolders :execrows
-- EXT2 R2-S3 / AUTH-13: an admin role's permissions changed; every user holding it (directly or through an active
-- group membership) loses its sessions at once.
DELETE FROM core.sessions s
WHERE s.user_id IN (
	SELECT b.subject_id FROM core.role_bindings b
	WHERE b.role_id = @role_id AND b.subject_type = 'user' AND (b.expires_at IS NULL OR b.expires_at > @now::timestamptz)
	UNION
	SELECT gm.user_id FROM core.role_bindings rb
	JOIN core.group_members gm ON gm.group_id = rb.subject_id
	WHERE rb.role_id = @role_id AND rb.subject_type = 'group'
	  AND (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)
	  AND (gm.expires_at IS NULL OR gm.expires_at > @now::timestamptz));

-- name: ServiceAccountControlledBy :one
-- EXT3 R2-S2: the user owns the service account, created it, or minted one of its tokens (it can act as the SA).
-- review2 B3: creator / minter are business data in core.service_account_controllers, which audit retention cannot
-- remove. The old audit-derived condition is kept as a union (never narrower than before) so an SA created or a token
-- minted by a pod still on the previous release, which wrote audit only, stays controlled. The audit half can be
-- dropped in a later release once every pod writes the table.
SELECT (EXISTS(SELECT 1 FROM core.service_accounts sa WHERE sa.id = @sa_id::uuid AND sa.owner_user_id = @user_id::uuid)
    OR EXISTS(SELECT 1 FROM core.service_account_controllers c
              WHERE c.service_account_id = @sa_id::uuid AND c.user_id = @user_id::uuid)
    OR EXISTS(SELECT 1 FROM core.audit_events ae
              WHERE ae.actor_type = 'user' AND ae.actor_id = @user_id::uuid
                AND ((ae.action = 'service_account.created' AND ae.target_type = 'service_account' AND ae.target_id = @sa_id::uuid)
                  OR (ae.action = 'service_account.token_created' AND ae.changes->>'service_account_id' = (@sa_id::uuid)::text))))::boolean AS controlled;

-- name: SubjectNames :many
SELECT id, name FROM core.users WHERE id = ANY(@user_ids::uuid[])
UNION ALL
SELECT id, name FROM core.groups WHERE id = ANY(@group_ids::uuid[])
UNION ALL
SELECT id, name FROM core.service_accounts WHERE id = ANY(@service_account_ids::uuid[]);

-- name: DeleteSessionsOnAdminGroupChange :execrows
-- AUTH-13: users joined or left groups; the ones whose change gives or takes an admin role lose their sessions at once.
DELETE FROM core.sessions s
WHERE s.user_id = ANY(@user_ids::uuid[])
  AND EXISTS (
	SELECT 1 FROM core.role_bindings b JOIN core.roles r ON r.id = b.role_id
	WHERE b.subject_type = 'group' AND b.subject_id = ANY(@group_ids::uuid[])
	  AND (b.expires_at IS NULL OR b.expires_at > @now::timestamptz)
	  AND (r.code = 'super_admin' OR EXISTS (SELECT 1 FROM core.role_permissions rp
	       WHERE rp.role_id = r.id AND rp.permission_code = ANY(@admin_permissions::text[]))));
