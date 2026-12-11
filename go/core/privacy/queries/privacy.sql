-- name: ListUnanonymizedAuditPII :many
-- Audit rows of one actor whose PII is not scrubbed yet (run on the webkit_privacy pool when configured).
SELECT p.audit_event_id, p.occurred_at, p.ip
FROM core.audit_pii p
JOIN core.audit_events e ON e.id = p.audit_event_id AND e.occurred_at = p.occurred_at
WHERE e.actor_id = @actor_id::uuid AND p.anonymized_at IS NULL;

-- name: AnonymizeAuditPIIRow :execrows
UPDATE core.audit_pii
SET ip = @ip, user_agent = '', actor_name = '', actor_email = '', anonymized_at = @now::timestamptz
WHERE audit_event_id = @audit_event_id AND occurred_at = @occurred_at AND anonymized_at IS NULL;

-- name: CompleteAnonymizationRequests :exec
UPDATE core.anonymization_requests SET completed_at = @now::timestamptz WHERE user_id = @user_id AND completed_at IS NULL;

-- name: AnonymizeAllUsers :execrows
UPDATE core.users
SET name = 'Staging User ' || left(id::text, 8),
    email = 'user-' || id::text || '@staging.invalid',
    anonymized_at = COALESCE(anonymized_at, @now::timestamptz),
    updated_at = @now::timestamptz;

-- name: ListAllUnanonymizedAuditPII :many
SELECT audit_event_id, occurred_at, ip FROM core.audit_pii WHERE anonymized_at IS NULL;

-- name: ScrubAuditPIIRow :execrows
UPDATE core.audit_pii SET ip = @ip, user_agent = '', actor_name = '', actor_email = '', anonymized_at = @now::timestamptz
WHERE audit_event_id = @audit_event_id AND occurred_at = @occurred_at;

-- name: DeleteAllSessions :execrows
DELETE FROM core.sessions;

-- name: ClearAllLoginEventPII :exec
UPDATE core.login_events SET ip = '', user_agent = '';

-- name: DestroyAllPrivacyKeys :exec
UPDATE core.user_privacy_keys SET key_material = '\x'::bytea, destroyed_at = @now::timestamptz WHERE destroyed_at IS NULL;

-- name: GetLatestNoticeVersion :one
SELECT COALESCE(MAX(version), 0)::int AS version FROM core.privacy_notices;

-- name: HasAcknowledged :one
SELECT EXISTS(SELECT 1 FROM core.privacy_acknowledgements WHERE user_id = @user_id AND notice_version = @notice_version)::boolean AS acknowledged;

-- name: GetLatestNotice :one
SELECT version, content, published_at FROM core.privacy_notices ORDER BY version DESC LIMIT 1;

-- name: GetAcknowledgedAt :one
SELECT acknowledged_at FROM core.privacy_acknowledgements WHERE user_id = @user_id AND notice_version = @notice_version;

-- name: PublishNotice :one
-- The next version is computed inside the statement; callers serialize through the surrounding transaction.
INSERT INTO core.privacy_notices (version, content, published_by, published_at)
SELECT COALESCE(MAX(version), 0) + 1, @content, @published_by, @published_at FROM core.privacy_notices
RETURNING version, content, published_at;

-- name: NoticeExists :one
SELECT EXISTS(SELECT 1 FROM core.privacy_notices WHERE version = @version)::boolean AS present;

-- name: AcknowledgeNotice :one
INSERT INTO core.privacy_acknowledgements (user_id, notice_version, acknowledged_at)
VALUES (@user_id, @notice_version, @acknowledged_at)
ON CONFLICT (user_id, notice_version) DO UPDATE SET acknowledged_at = core.privacy_acknowledgements.acknowledged_at
RETURNING acknowledged_at;

-- name: GetPersonalProfile :one
SELECT id, email::text AS email, name, status, locale, anonymized_at, created_at, updated_at, last_login_at
FROM core.users WHERE id = @id;

-- name: ListPersonalIdentities :many
SELECT id, provider_id, issuer, subject, email_at_link, linked_at, last_login_at FROM core.identities WHERE user_id = @user_id;

-- name: ListPersonalSessions :many
-- Never select id_hash: it is the session secret.
SELECT state, created_at, last_seen_at, expires_at, ip, user_agent, auth_method
FROM core.sessions WHERE user_id = @user_id ORDER BY created_at DESC;

-- name: ListPersonalLoginEvents :many
SELECT at, ip, user_agent, method FROM core.login_events WHERE user_id = @user_id ORDER BY at DESC LIMIT 200;

-- name: ListPersonalAcknowledgements :many
SELECT notice_version, acknowledged_at FROM core.privacy_acknowledgements WHERE user_id = @user_id ORDER BY notice_version ASC;

-- name: ListPersonalSavedFilters :many
SELECT id, name, target, query, is_shared, created_at FROM core.saved_filters WHERE owner_user_id = @owner_user_id;

-- name: LockUserForAnonymize :one
SELECT status, anonymized_at, version FROM core.users WHERE id = @id FOR UPDATE;

-- name: AnonymizeUser :one
UPDATE core.users u
SET name = @name, email = @email, anonymized_at = @now::timestamptz, version = version + 1, updated_at = @now::timestamptz
WHERE u.id = @id
RETURNING u.id, u.email::text AS email, u.name, u.status, u.locale, u.version, u.anonymized_at, u.created_at, u.updated_at,
  EXISTS(SELECT 1 FROM core.mfa_factors f WHERE f.user_id = u.id AND f.confirmed_at IS NOT NULL) AS is_mfa_enrolled;

-- name: DestroyUserPrivacyKey :exec
UPDATE core.user_privacy_keys SET key_material = '\x'::bytea, destroyed_at = @now::timestamptz
WHERE user_id = @user_id AND destroyed_at IS NULL;

-- name: DeleteUserSessions :exec
DELETE FROM core.sessions WHERE user_id = @user_id;

-- name: DeleteUserIdentities :exec
DELETE FROM core.identities WHERE user_id = @user_id;

-- name: ClearUserLoginEventPII :exec
UPDATE core.login_events SET ip = '', user_agent = '' WHERE user_id = @user_id;

-- name: InsertAnonymizationRequest :exec
INSERT INTO core.anonymization_requests (id, user_id, reason, requested_by, created_at)
VALUES (@id, @user_id, @reason, @requested_by, @created_at);

-- name: DeleteUserAuthSecrets :exec
-- EXT M7: an anonymized account can never authenticate again: drop password, MFA factors (webauthn cascades),
-- recovery codes, pending one-time links, known devices, and revoke its API tokens, in one statement.
WITH c AS (DELETE FROM core.credentials WHERE user_id = @user_id),
     f AS (DELETE FROM core.mfa_factors WHERE user_id = @user_id),
     rc AS (DELETE FROM core.recovery_codes WHERE user_id = @user_id),
     pr AS (DELETE FROM core.password_resets WHERE user_id = @user_id),
     inv AS (DELETE FROM core.invitations WHERE user_id = @user_id),
     ec AS (DELETE FROM core.email_changes WHERE user_id = @user_id),
     kd AS (DELETE FROM core.known_devices WHERE user_id = @user_id)
UPDATE core.api_tokens SET revoked_at = COALESCE(revoked_at, @now::timestamptz)
WHERE owner_type = 'user' AND owner_id = @user_id;
