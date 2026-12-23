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

-- name: ListAllUserIDs :many
-- COR-01: every user of the copy, for the modules' AnonymizeProvider.
SELECT id FROM core.users ORDER BY id;

-- name: InvalidateAllPasswords :execrows
-- COR-01 / COR-Q1: the account keeps its status, but no original password works: '!' never parses as an argon2id hash
-- (auth.VerifyPassword returns false). A staging admin is created afterwards with create-admin.
UPDATE core.credentials SET password_hash = '!anonymized-copy' WHERE password_hash <> '!anonymized-copy';

-- name: DeleteAllAuthSecrets :one
-- COR-01: every second factor (webauthn_credentials cascade from mfa_factors), recovery code, known device and pending
-- one-time link (reset, invitation, email change).
WITH f AS (DELETE FROM core.mfa_factors RETURNING 1),
     rc AS (DELETE FROM core.recovery_codes RETURNING 1),
     kd AS (DELETE FROM core.known_devices RETURNING 1),
     pr AS (DELETE FROM core.password_resets RETURNING 1),
     inv AS (DELETE FROM core.invitations RETURNING 1),
     ec AS (DELETE FROM core.email_changes RETURNING 1)
SELECT (SELECT count(*) FROM f)::bigint AS mfa_factors,
       (SELECT count(*) FROM rc)::bigint AS recovery_codes,
       (SELECT count(*) FROM kd)::bigint AS known_devices,
       ((SELECT count(*) FROM pr) + (SELECT count(*) FROM inv) + (SELECT count(*) FROM ec))::bigint AS one_time_links;

-- name: DeleteAllMachineSecrets :one
-- COR-01: API, SCIM and service-account tokens, machine_tx credentials (token_hash / certificate_hash are NOT NULL or
-- UNIQUE, so the rows go) and the single-use human_tx / machine_tx proofs.
WITH at AS (DELETE FROM core.api_tokens RETURNING 1),
     st AS (DELETE FROM core.scim_tokens RETURNING 1),
     mc AS (DELETE FROM core.machine_credentials RETURNING 1),
     mp AS (DELETE FROM core.machine_tx_proofs RETURNING 1),
     hp AS (DELETE FROM core.human_tx_proofs RETURNING 1)
SELECT ((SELECT count(*) FROM at) + (SELECT count(*) FROM st))::bigint AS tokens,
       (SELECT count(*) FROM mc)::bigint AS machine_credentials,
       ((SELECT count(*) FROM mp) + (SELECT count(*) FROM hp))::bigint AS tx_proofs;

-- name: ScrubAllIdentities :execrows
-- COR-01: SSO links stay (user_id, provider) but no longer carry the IdP subject or the email seen at link time.
-- Runs after AnonymizeAllUsers: email_at_link takes the staging address.
UPDATE core.identities i
SET subject = 'staging-' || i.id::text, email_at_link = u.email::text, version = i.version + 1
FROM core.users u
WHERE u.id = i.user_id AND (i.subject <> 'staging-' || i.id::text OR i.email_at_link <> u.email::text);

-- name: DeleteAllDataIO :one
-- COR-01: import rows hold the raw CSV lines (emails, names), export files the rendered data.
WITH ir AS (DELETE FROM core.import_rows RETURNING 1),
     im AS (DELETE FROM core.imports RETURNING 1),
     ch AS (DELETE FROM core.exports_chunks RETURNING 1),
     ex AS (DELETE FROM core.exports RETURNING 1)
SELECT (SELECT count(*) FROM ir)::bigint AS import_rows,
       (SELECT count(*) FROM im)::bigint AS imports,
       ((SELECT count(*) FROM ch) + (SELECT count(*) FROM ex))::bigint AS exports;

-- name: DeleteAllQueuedPII :one
-- COR-01: queues and caches that copy personal data or would act on it in staging: jobs (sealed email payloads with
-- recipients, results), outbox events and their deliveries, notifications, cached idempotent responses, throttle and
-- rate-limit keys (emails, IPs), and plugin audit entries not yet drained (ip, user agent, actor name and email).
WITH j AS (DELETE FROM core.jobs RETURNING 1),
     ed AS (DELETE FROM core.event_deliveries RETURNING 1),
     oe AS (DELETE FROM core.outbox_events RETURNING 1),
     n AS (DELETE FROM core.notifications RETURNING 1),
     ik AS (DELETE FROM core.idempotency_keys RETURNING 1),
     rl AS (DELETE FROM core.rate_limits RETURNING 1),
     th AS (DELETE FROM core.auth_throttle RETURNING 1),
     ap AS (DELETE FROM core.audit_plugin_pending RETURNING 1)
SELECT (SELECT count(*) FROM j)::bigint AS jobs,
       ((SELECT count(*) FROM ed) + (SELECT count(*) FROM oe))::bigint AS events,
       (SELECT count(*) FROM n)::bigint AS notifications,
       ((SELECT count(*) FROM ik) + (SELECT count(*) FROM rl) + (SELECT count(*) FROM th))::bigint AS caches,
       (SELECT count(*) FROM ap)::bigint AS audit_plugin_pending;

-- name: CanDeleteAuditQuarantine :one
-- webkit_app has no DELETE on the quarantine (p7); a login that lacks it skips the step instead of failing the copy.
SELECT has_table_privilege('core.audit_plugin_quarantine', 'DELETE')::boolean AS allowed;

-- name: DeleteAllAuditQuarantine :execrows
DELETE FROM core.audit_plugin_quarantine;

-- name: CountAuditQuarantine :one
SELECT count(*)::bigint AS n FROM core.audit_plugin_quarantine;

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

-- name: SetAnonymizeCopyState :exec
-- COR-01: anonymize-copy records how far it got in core.system_settings (no registered setting has this key, so the
-- settings API never lists it): 'partial' commits with the core step, 'complete' once every plugin provider succeeded.
INSERT INTO core.system_settings (key, value, updated_at)
VALUES ('anonymize_copy.state', jsonb_build_object('state', @state::text, 'at', @now::timestamptz), @now::timestamptz)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_by = NULL, updated_at = EXCLUDED.updated_at;

-- name: GetAnonymizeCopyState :one
SELECT COALESCE((SELECT value->>'state' FROM core.system_settings WHERE key = 'anonymize_copy.state'), '')::text AS state;
