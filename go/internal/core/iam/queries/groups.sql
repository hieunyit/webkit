-- name: GetGroup :one
SELECT g.id, g.name, g.description,
       (SELECT count(*) FROM core.group_members gm WHERE gm.group_id = g.id AND (gm.expires_at IS NULL OR gm.expires_at > @now::timestamptz))::bigint AS member_count,
       g.version, g.created_at, g.updated_at, g.source
FROM core.groups g
WHERE g.id = @id;

-- name: InsertGroup :exec
INSERT INTO core.groups(id, name, description) VALUES (@id, @name, @description);

-- name: GroupIDByName :one
SELECT id FROM core.groups WHERE lower(name) = lower(@name::text);

-- name: UpdateGroup :execrows
UPDATE core.groups SET name = @name, description = @description, version = version + 1, updated_at = now() WHERE id = @id AND version = @version;

-- name: LockGroupName :one
SELECT name FROM core.groups WHERE id = @id FOR UPDATE;

-- name: CountGroupBindings :one
SELECT count(*) FROM core.role_bindings WHERE subject_type = 'group' AND subject_id = @group_id;

-- name: DeleteGroup :exec
DELETE FROM core.groups WHERE id = @id;

-- name: SubjectBindingScopes :many
SELECT DISTINCT scope_module, scope_kind, scope_id
FROM core.role_bindings
WHERE subject_type = @subject_type AND subject_id = @subject_id AND (expires_at IS NULL OR expires_at > @now::timestamptz);

-- name: GetGroupMember :one
SELECT u.id, u.name, u.email, gm.source, gm.expires_at, gm.added_by, gm.added_at
FROM core.group_members gm
JOIN core.users u ON u.id = gm.user_id
WHERE gm.group_id = @group_id AND gm.user_id = @user_id;

-- name: ActiveUserExists :one
SELECT EXISTS(SELECT 1 FROM core.users WHERE id = @id AND status <> 'disabled') AS ok;

-- name: InsertGroupMember :exec
INSERT INTO core.group_members(group_id, user_id, source, expires_at, added_by)
VALUES (@group_id, @user_id, 'manual', @expires_at, @added_by);

-- name: GroupHasActiveBindings :one
SELECT EXISTS(SELECT 1 FROM core.role_bindings WHERE subject_type = 'group' AND subject_id = @group_id AND (expires_at IS NULL OR expires_at > @now::timestamptz)) AS ok;

-- name: ListMemberManagers :many
SELECT DISTINCT rb.subject_id FROM core.role_bindings rb
JOIN core.roles r ON r.id = rb.role_id
LEFT JOIN core.role_permissions rp ON rp.role_id = r.id AND rp.permission_code = 'member:manage'
WHERE rb.subject_type = 'user' AND (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)
  AND (r.code = 'super_admin' OR rp.permission_code IS NOT NULL)
  AND rb.subject_id <> @except_user_id;

-- name: LockGroupMemberSource :one
SELECT source, expires_at FROM core.group_members WHERE group_id = @group_id AND user_id = @user_id FOR UPDATE;

-- name: DeleteExpiredGroupMember :exec
-- EXT H3: an expired membership no longer exists (RBAC-05); re-adding goes through POST and its anti-escalation check.
DELETE FROM core.group_members WHERE group_id = @group_id AND user_id = @user_id
  AND expires_at IS NOT NULL AND expires_at <= @now::timestamptz;

-- name: UpdateGroupMemberExpiry :exec
UPDATE core.group_members SET expires_at = @expires_at WHERE group_id = @group_id AND user_id = @user_id;

-- name: DeleteGroupMember :exec
DELETE FROM core.group_members WHERE group_id = @group_id AND user_id = @user_id;

-- name: GroupBindingGrants :many
SELECT rb.scope_module, rb.scope_kind, rb.scope_id, r.code AS role_code,
       COALESCE(array_agg(rp.permission_code) FILTER (WHERE rp.permission_code IS NOT NULL), '{}')::text[] AS permissions
FROM core.role_bindings rb
JOIN core.roles r ON r.id = rb.role_id
LEFT JOIN core.role_permissions rp ON rp.role_id = r.id
WHERE rb.subject_type = 'group' AND rb.subject_id = @group_id AND (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)
GROUP BY rb.id, r.code;

-- name: GroupsGrantSuperAdmin :one
-- SEC-27 (COMPLIANCE v5 gap #2): whether one of the groups holds an active super_admin binding, i.e. adding a member
-- grants super admin indirectly.
SELECT EXISTS(SELECT 1 FROM core.role_bindings rb JOIN core.roles r ON r.id = rb.role_id
              WHERE rb.subject_type = 'group' AND rb.subject_id = ANY(@group_ids::uuid[]) AND r.code = 'super_admin'
                AND (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)) AS ok;

-- name: GroupsInviteInfo :many
-- EXT4 #7a: existence + active bindings of every group of an invitation batch in one round trip. A group without
-- bindings yields one row with has_binding = false; a missing group yields none.
SELECT g.id AS group_id, (rb.id IS NOT NULL)::boolean AS has_binding,
       rb.scope_module, rb.scope_kind, rb.scope_id, r.code AS role_code,
       COALESCE(array_agg(rp.permission_code) FILTER (WHERE rp.permission_code IS NOT NULL), '{}')::text[] AS permissions
FROM core.groups g
LEFT JOIN core.role_bindings rb ON rb.subject_type = 'group' AND rb.subject_id = g.id
     AND (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz)
LEFT JOIN core.roles r ON r.id = rb.role_id
LEFT JOIN core.role_permissions rp ON rp.role_id = r.id
WHERE g.id = ANY(@group_ids::uuid[])
GROUP BY g.id, rb.id, r.code;

-- name: SuperAdminGroupIDs :many
-- EXT4 #7a: GroupsGrantSuperAdmin for a whole :batchInvite at once: which of the groups hold an active super_admin binding.
SELECT DISTINCT rb.subject_id::uuid AS group_id FROM core.role_bindings rb JOIN core.roles r ON r.id = rb.role_id
WHERE rb.subject_type = 'group' AND rb.subject_id = ANY(@group_ids::uuid[]) AND r.code = 'super_admin'
  AND (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz);

-- name: DeleteGroupScopedBindings :many
-- Bindings on a plugin scope that is backed by the group (core.machine_group_scopes): they go with the group.
DELETE FROM core.role_bindings rb
USING core.machine_group_scopes gs
WHERE rb.scope_module = gs.plugin_id AND rb.scope_kind = gs.scope_kind AND rb.scope_id = @group_id::uuid
RETURNING rb.id, rb.subject_type, rb.subject_id, rb.role_id, rb.scope_module, rb.scope_kind;
