-- name: ScimUserGet :one
SELECT email,name,status,created_at,updated_at FROM core.users WHERE id = @id;

-- name: ScimUsersCount :one
SELECT count(*) FROM core.users WHERE (sqlc.narg('email')::citext IS NULL OR email = sqlc.narg('email')::citext);

-- name: ScimUsersList :many
SELECT id,email,name,status,created_at,updated_at FROM core.users WHERE (sqlc.narg('email')::citext IS NULL OR email = sqlc.narg('email')::citext)
ORDER BY created_at LIMIT @row_limit OFFSET @row_offset;

-- name: ScimUserInsert :one
INSERT INTO core.users(email,name,status,scim_managed) VALUES(@email,@name,@status,true) ON CONFLICT (email) DO NOTHING RETURNING id;

-- name: ScimUserStatusForUpdate :one
-- EXT M4: SCIM only manages accounts it provisioned (scim_managed) or that are linked to the IdP (identities);
-- anonymized accounts are out of reach.
SELECT u.status, u.email::text AS email, u.name, u.scim_managed, (u.anonymized_at IS NOT NULL)::boolean AS anonymized,
       EXISTS(SELECT 1 FROM core.identities i WHERE i.user_id = u.id)::boolean AS idp_linked
FROM core.users u WHERE u.id = @id FOR UPDATE;

-- name: ScimUserSetName :exec
UPDATE core.users SET name = @name, version=version+1, updated_at=now() WHERE id = @id;

-- name: ScimUserSetEmail :exec
UPDATE core.users SET email = @email, version=version+1, updated_at=now() WHERE id = @id;

-- name: ScimUserSetStatus :exec
UPDATE core.users SET status = @status, reactivated_at = CASE WHEN @status = 'active' THEN now() ELSE reactivated_at END,
       version=version+1, updated_at=now() WHERE id = @id;

-- name: ScimUserExists :one
SELECT count(*) FROM core.users WHERE id = @id;

-- name: ScimGroupGet :one
SELECT name,created_at,updated_at FROM core.groups WHERE id = @id;

-- name: ScimGroupMembers :many
SELECT user_id FROM core.group_members WHERE group_id = @group_id AND source='scim' ORDER BY added_at, user_id;

-- name: ScimGroupsCount :one
SELECT count(*) FROM core.groups WHERE (sqlc.narg('name')::text IS NULL OR lower(name) = lower(sqlc.narg('name')::text));

-- name: ScimGroupIDs :many
SELECT id FROM core.groups WHERE (sqlc.narg('name')::text IS NULL OR lower(name) = lower(sqlc.narg('name')::text))
ORDER BY lower(name), id LIMIT @row_limit OFFSET @row_offset;

-- name: ScimGroupMemberAdd :execrows
INSERT INTO core.group_members(group_id,user_id,source) SELECT @group_id,u.id,'scim' FROM core.users u WHERE u.id = @user_id ON CONFLICT DO NOTHING;

-- name: ScimGroupTouch :exec
UPDATE core.groups SET version=version+1, updated_at=now() WHERE id = @id;

-- name: ScimGroupInsert :exec
INSERT INTO core.groups(id,name,source) VALUES(@id,@name,'scim'); -- N6: groups.source

-- name: ScimGroupLock :one
SELECT name, source FROM core.groups WHERE id = @id FOR UPDATE;

-- name: ScimGroupRename :exec
UPDATE core.groups SET name = @name, version=version+1, updated_at=now() WHERE id = @id;

-- name: ScimGroupBindingCount :one
SELECT count(*) FROM core.role_bindings WHERE subject_type='group' AND subject_id = @group_id;

-- name: ScimGroupDelete :exec
DELETE FROM core.groups WHERE id = @id;

-- name: ScimGroupMembersClear :exec
DELETE FROM core.group_members WHERE group_id = @group_id AND source='scim';

-- name: ScimGroupMemberRemove :exec
DELETE FROM core.group_members WHERE group_id = @group_id AND user_id = @user_id AND source='scim';

-- name: ScimUserIsSuper :one
SELECT is_super_admin FROM core.users WHERE id = @id;

-- name: ScimUserBindingsDelete :many
DELETE FROM core.role_bindings WHERE subject_type = 'user' AND subject_id = @user_id RETURNING id, role_id;

-- name: ScimUserMembershipsDelete :many
DELETE FROM core.group_members WHERE user_id = @user_id RETURNING group_id, source;

-- name: ScimMemberEligibility :one
-- EXT2 R2-S4: who SCIM may put into a group: not a super admin, not anonymized, and an account SCIM provisioned or
-- that is linked to the IdP.
SELECT u.is_super_admin, u.scim_managed, (u.anonymized_at IS NOT NULL)::boolean AS anonymized,
       EXISTS(SELECT 1 FROM core.identities i WHERE i.user_id = u.id)::boolean AS idp_linked
FROM core.users u WHERE u.id = @id;

-- name: ScimGroupMemberIDs :many
SELECT user_id FROM core.group_members WHERE group_id = @group_id AND (expires_at IS NULL OR expires_at > @now::timestamptz);
