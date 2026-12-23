-- name: GetUserRef :one
SELECT id, email, name, status, locale, version FROM core.users WHERE id = @id;

-- name: GetUsersRef :many
SELECT id, email, name, status, locale, version FROM core.users WHERE id = ANY(@ids::uuid[]);

-- name: GetUserView :one
SELECT u.id, u.email, u.name, u.locale, u.status,
       EXISTS(SELECT 1 FROM core.mfa_factors f WHERE f.user_id = u.id AND f.confirmed_at IS NOT NULL) AS is_mfa_enrolled,
       u.disable_at, u.last_login_at, u.version, u.created_at, u.updated_at, u.scim_managed
FROM core.users u
WHERE u.id = @id;

-- name: ListUserViewsByIDs :many
-- P3b: the response of POST /users:batchInvite in one query (was one GetUserView per user).
SELECT u.id, u.email, u.name, u.locale, u.status,
       EXISTS(SELECT 1 FROM core.mfa_factors f WHERE f.user_id = u.id AND f.confirmed_at IS NOT NULL) AS is_mfa_enrolled,
       u.disable_at, u.last_login_at, u.version, u.created_at, u.updated_at, u.scim_managed
FROM core.users u
WHERE u.id = ANY(@ids::uuid[]);

-- name: SearchUserDirectory :many
SELECT id, name, email FROM core.users
WHERE status IN ('active','invited','locked')
  AND (name ILIKE @pattern::text OR email::text ILIKE @pattern::text)
ORDER BY lower(name), id
LIMIT @row_limit;

-- name: GetRolesInviteInfo :many
-- EXT4 #7a: code, permissions and global-only flag of every role of an invitation (or :batchInvite) in one round trip.
SELECT r.id, COALESCE(r.code,'')::text AS code,
       COALESCE(array_agg(rp.permission_code) FILTER (WHERE rp.permission_code IS NOT NULL), '{}')::text[] AS permissions,
       COALESCE(bool_or(p.is_global_only), false)::boolean AS has_global_only
FROM core.roles r
LEFT JOIN core.role_permissions rp ON rp.role_id = r.id
LEFT JOIN core.permissions p ON p.code = rp.permission_code
WHERE r.id = ANY(@ids::uuid[])
GROUP BY r.id;

-- name: GetRoleCode :one
SELECT COALESCE(code,'')::text AS code FROM core.roles WHERE id = @id;

-- name: InsertInvitedUser :exec
INSERT INTO core.users(id, email, name, locale, status, is_super_admin) VALUES (@id, @email, @name, @locale, 'invited', @is_super_admin);

-- name: UserIDByEmail :one
SELECT id FROM core.users WHERE email = @email;

-- name: UsersByEmails :many
-- P3b: one existence check for a whole :batchInvite (was one UserEmailExists per item).
SELECT id, email::text AS email FROM core.users WHERE email = ANY(sqlc.arg('emails')::citext[]);

-- name: InsertInvitedUsers :exec
-- P3b: one multi-row insert for a whole :batchInvite.
INSERT INTO core.users(id, email, name, locale, status, is_super_admin)
SELECT unnest(@ids::uuid[]), unnest(@emails::text[]), unnest(@names::text[]), unnest(@locales::text[]), 'invited', unnest(@supers::bool[]);

-- name: AddManualGroupMembers :exec
INSERT INTO core.group_members(group_id, user_id, source, added_by)
SELECT unnest(@group_ids::uuid[]), unnest(@user_ids::uuid[]), 'manual', sqlc.narg('added_by')::uuid
ON CONFLICT DO NOTHING;

-- name: InsertInvitedBindings :batchexec
-- P3b: pgx batch (one round trip) for the role bindings of a :batchInvite; scope/expiry are nullable per row.
INSERT INTO core.role_bindings(id, subject_type, subject_id, role_id, scope_module, scope_kind, scope_id, expires_at, created_by)
VALUES (@id, 'user', @subject_id, @role_id, @scope_module, @scope_kind, @scope_id, @expires_at, @created_by)
ON CONFLICT DO NOTHING;

-- name: UserEmailExists :one
SELECT EXISTS(SELECT 1 FROM core.users WHERE email = @email) AS ok;

-- name: AddManualGroupMember :exec
INSERT INTO core.group_members(group_id, user_id, source, added_by) VALUES (@group_id, @user_id, 'manual', @added_by) ON CONFLICT DO NOTHING;

-- name: InsertInvitedBinding :exec
INSERT INTO core.role_bindings(id, subject_type, subject_id, role_id, scope_module, scope_kind, scope_id, expires_at, created_by)
VALUES (@id, 'user', @subject_id, @role_id, @scope_module, @scope_kind, @scope_id, @expires_at, @created_by)
ON CONFLICT DO NOTHING;

-- name: UpdateUserProfile :execrows
UPDATE core.users SET name = @name, locale = @locale, disable_at = @disable_at, version = version + 1, updated_at = now()
WHERE id = @id AND version = @version;

-- name: LockUserEmailStatus :one
SELECT email, status FROM core.users WHERE id = @id FOR UPDATE;

-- name: LockUserStatus :one
SELECT status FROM core.users WHERE id = @id FOR UPDATE;

-- name: GetUserStatus :one
SELECT status FROM core.users WHERE id = @id;

-- name: GetUserEmailStatus :one
SELECT email, status FROM core.users WHERE id = @id;

-- name: LockUserEmail :one
SELECT email FROM core.users WHERE id = @id FOR UPDATE;

-- name: RevokeInvitations :exec
UPDATE core.invitations SET revoked_at = now() WHERE user_id = @user_id AND used_at IS NULL AND revoked_at IS NULL;

-- name: DeleteOpenPasswordResets :exec
DELETE FROM core.password_resets WHERE user_id = @user_id AND used_at IS NULL;

-- name: DeleteOpenEmailChanges :exec
DELETE FROM core.email_changes WHERE user_id = @user_id AND used_at IS NULL;

-- name: MarkInvitationRevokedUser :exec
UPDATE core.users SET status = 'disabled', is_super_admin = false, disabled_at = now(), disable_reason = 'invitation_revoked', version = version + 1, updated_at = now() WHERE id = @id;

-- name: LockUser :exec
UPDATE core.users SET status = 'locked', locked_at = now(), lock_reason = @reason, version = version + 1, updated_at = now() WHERE id = @id;

-- name: LockInactiveUser :exec
UPDATE core.users SET status = 'locked', locked_at = @locked_at, lock_reason = 'inactive_lock', version = version + 1, updated_at = now() WHERE id = @id AND status = 'active';

-- name: UnlockUser :exec
UPDATE core.users SET status = 'active', locked_at = NULL, lock_reason = NULL, reactivated_at = now(), version = version + 1, updated_at = now() WHERE id = @id;

-- name: EnableUser :exec
UPDATE core.users SET status = 'active', is_super_admin = false, disabled_at = NULL, disable_reason = NULL, reactivated_at = now(), version = version + 1, updated_at = now() WHERE id = @id;

-- name: DisableUser :exec
UPDATE core.users
SET status = 'disabled', is_super_admin = false, disabled_at = now(), disable_reason = @reason, disable_at = NULL, version = version + 1, updated_at = now()
WHERE id = @id;

-- name: DeleteUserBindings :many
DELETE FROM core.role_bindings
WHERE subject_type = 'user' AND subject_id = @user_id
RETURNING id, role_id, scope_module, scope_kind, scope_id;

-- name: DeleteUserGroupMemberships :many
DELETE FROM core.group_members WHERE user_id = @user_id RETURNING group_id, source;

-- name: TransferServiceAccounts :execrows
UPDATE core.service_accounts SET owner_user_id = @to_user_id, version = version + 1, updated_at = now() WHERE owner_user_id = @from_user_id;

-- name: ListScheduledDisable :many
SELECT id FROM core.users WHERE disable_at IS NOT NULL AND disable_at <= @now::timestamptz AND status <> 'disabled';

-- name: ListInactiveWarnCandidates :many
-- COR-04: every active user idle since warn_cutoff (7 days before the lock) without a warning for this idle period,
-- including users already past the lock cutoff: they are warned first and locked a full window later. A warning older
-- than the last activity belongs to an earlier idle period (the user signed in since) and does not count.
SELECT id, email FROM core.users
WHERE status = 'active'
  -- GREATEST skips NULLs: never signed in, never reactivated = the creation time
  AND GREATEST(created_at, last_login_at, reactivated_at) <= @warn_cutoff::timestamptz
  AND (inactive_warned_at IS NULL OR inactive_warned_at < GREATEST(created_at, last_login_at, reactivated_at));

-- name: MarkInactiveWarned :execrows
-- COR-04: in the transaction of the warning notification; the user must still be active.
UPDATE core.users SET inactive_warned_at = @warned_at WHERE id = @id AND status = 'active';

-- name: ListInactiveLockCandidates :many
-- COR-04: idle since cutoff AND warned for this idle period at least the warning window ago (warned_before).
SELECT id, email FROM core.users
WHERE status = 'active'
  AND GREATEST(created_at, last_login_at, reactivated_at) <= @cutoff::timestamptz
  AND inactive_warned_at IS NOT NULL
  AND inactive_warned_at >= GREATEST(created_at, last_login_at, reactivated_at)
  AND inactive_warned_at <= @warned_before::timestamptz;

-- name: ListActiveSuperAdminsForUpdate :many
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

-- name: IsSuperAdminAnyStatus :one
-- EXT4 #1: target side of the super admin guard. Any status (a locked or invited super admin is still one once
-- reactivated): the flag, a direct super_admin binding, or membership in a group holding super_admin.
SELECT (EXISTS(
	SELECT 1 FROM core.users u WHERE u.id = @user_id::uuid AND u.is_super_admin = true
) OR EXISTS(
	SELECT 1 FROM core.role_bindings rb JOIN core.roles r ON r.id = rb.role_id
	WHERE r.code = 'super_admin' AND (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz) AND (
		(rb.subject_type = 'user' AND rb.subject_id = @user_id::uuid)
		OR (rb.subject_type = 'group' AND rb.subject_id IN (
			SELECT gm.group_id FROM core.group_members gm
			WHERE gm.user_id = @user_id::uuid AND (gm.expires_at IS NULL OR gm.expires_at > @now::timestamptz)))
	)
))::boolean AS ok;

-- name: CountUserSessionsTotal :one
SELECT count(*) FROM core.sessions WHERE user_id = @user_id AND state = 'active' AND expires_at > @now::timestamptz;

-- name: ListOwnedServiceAccounts :many
SELECT id, name, status FROM core.service_accounts WHERE owner_user_id = @owner_user_id ORDER BY name;

-- name: ListUserAPITokens :many
SELECT id, name, expires_at FROM core.api_tokens WHERE owner_type = 'user' AND owner_id = @owner_id AND revoked_at IS NULL AND expires_at > @now::timestamptz ORDER BY created_at;

-- name: LockRowVersionUser :one
SELECT version FROM core.users WHERE id = @id FOR UPDATE;

-- name: LockRowVersionGroup :one
SELECT version FROM core.groups WHERE id = @id FOR UPDATE;

-- name: LockRowVersionServiceAccount :one
SELECT version FROM core.service_accounts WHERE id = @id FOR UPDATE;

-- name: UserGroupsBatch :many
-- Active (non-expired) group memberships for a page of users: one query per page, served by group_members_user_idx.
SELECT gm.user_id, g.id AS group_id, g.name
FROM core.group_members gm
JOIN core.groups g ON g.id = gm.group_id
WHERE gm.user_id = ANY(@user_ids::uuid[]) AND (gm.expires_at IS NULL OR gm.expires_at > @now)
ORDER BY gm.user_id, lower(g.name), g.id;

-- name: UserAuthMethodsBatch :many
-- Sign-in methods of a page of users: 'password' (credentials row), 'sso:<provider>' (linked identity) and
-- 'mfa:<type>' (confirmed second factor). One round trip per page, each branch an index lookup by user_id.
SELECT user_id, method FROM (
  SELECT c.user_id, 'password'::text AS method FROM core.credentials c WHERE c.user_id = ANY(@user_ids::uuid[])
  UNION
  SELECT i.user_id, 'sso:' || i.provider_id FROM core.identities i WHERE i.user_id = ANY(@user_ids::uuid[])
  UNION
  SELECT f.user_id, 'mfa:' || f.type FROM core.mfa_factors f WHERE f.user_id = ANY(@user_ids::uuid[]) AND f.confirmed_at IS NOT NULL
) m
ORDER BY user_id, CASE WHEN method = 'password' THEN 0 WHEN method LIKE 'sso:%' THEN 1 ELSE 2 END, method;

-- name: UserIsAnonymized :one
SELECT (anonymized_at IS NOT NULL)::boolean AS anonymized FROM core.users WHERE id = @id;
