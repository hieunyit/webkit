-- name: IdentityLogin :one
SELECT u.id AS user_id, u.email, u.status, EXISTS(SELECT 1 FROM core.credentials c WHERE c.user_id = u.id)::boolean AS has_password, i.id AS identity_id
FROM core.identities i JOIN core.users u ON u.id = i.user_id WHERE i.issuer = @issuer AND i.subject = @subject;

-- name: UserForSSOByEmail :one
SELECT id, email, status, is_super_admin, scim_managed, EXISTS(SELECT 1 FROM core.credentials c WHERE c.user_id = u.id)::boolean AS has_password,
       EXISTS(SELECT 1 FROM core.identities i WHERE i.user_id = u.id)::boolean AS idp_linked, (u.last_login_at IS NOT NULL)::boolean AS signed_in
FROM core.users u WHERE u.email = @email;

-- name: UserForSSOLock :one
-- UserForSSOByEmail re-read under the row lock before an identity is linked without a confirmation.
SELECT id, email, status, is_super_admin, scim_managed, EXISTS(SELECT 1 FROM core.credentials c WHERE c.user_id = u.id)::boolean AS has_password,
       EXISTS(SELECT 1 FROM core.identities i WHERE i.user_id = u.id)::boolean AS idp_linked, (u.last_login_at IS NOT NULL)::boolean AS signed_in
FROM core.users u WHERE u.id = @id FOR NO KEY UPDATE OF u;

-- name: UserInsertJIT :one
INSERT INTO core.users(email,name,status) VALUES(@email,@name,'active') RETURNING id;

-- name: IdentityInsert :exec
INSERT INTO core.identities(user_id,provider_id,issuer,subject,email_at_link) VALUES(@user_id,@provider_id,@issuer,@subject,@email_at_link);

-- name: UserActivateInvited :execrows
UPDATE core.users SET status='active', version=version+1 WHERE id = @id AND status='invited';

-- name: IdentityTouchLogin :exec
UPDATE core.identities SET last_login_at=now() WHERE issuer = @issuer AND subject = @subject;

-- name: HasGroupMembersTable :one
SELECT (to_regclass('core.group_members') IS NOT NULL)::boolean;

-- name: HasGroupTables :one
SELECT (to_regclass('core.groups') IS NOT NULL AND to_regclass('core.group_members') IS NOT NULL)::boolean;

-- name: HasRoleTables :one
SELECT (to_regclass('core.role_bindings') IS NOT NULL AND to_regclass('core.roles') IS NOT NULL)::boolean;

-- name: IdpMappedGroups :many
SELECT group_id FROM core.idp_group_mappings WHERE provider_id = @provider_id AND idp_group = ANY(@groups::text[]);

-- name: GroupMembersDeleteIdpExcept :many
DELETE FROM core.group_members WHERE user_id = @user_id AND source='idp' AND group_id <> ALL(@keep::uuid[]) RETURNING group_id;

-- name: GroupMemberInsertIdp :execrows
INSERT INTO core.group_members(group_id,user_id,source) VALUES(@group_id,@user_id,'idp') ON CONFLICT DO NOTHING;

-- name: SessionsDeleteBySSOSid :exec
DELETE FROM core.sessions WHERE sso_issuer = @issuer AND sso_sid = @sid;

-- name: SessionsDeleteByIdentity :exec
DELETE FROM core.sessions WHERE user_id IN (SELECT user_id FROM core.identities WHERE issuer = @issuer AND subject = @subject);

-- name: SuperAdminGroups :many
-- SEC-27 (COMPLIANCE v5 gap #2): the groups among group_ids holding an active super_admin binding.
SELECT DISTINCT rb.subject_id FROM core.role_bindings rb JOIN core.roles r ON r.id = rb.role_id
WHERE rb.subject_type = 'group' AND rb.subject_id = ANY(@group_ids::uuid[]) AND r.code = 'super_admin'
  AND (rb.expires_at IS NULL OR rb.expires_at > @now::timestamptz);
