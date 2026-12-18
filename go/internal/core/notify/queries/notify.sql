-- name: GetNotificationPrefs :one
SELECT in_app, email, digest FROM core.notification_preferences
WHERE user_id = @user_id AND notification_type = @notification_type;

-- name: GetGlobalNotificationPrefs :one
SELECT COALESCE(data #>> '{notifications,in_app}' NOT IN ('false', 'off'), true)::boolean AS in_app,
       COALESCE(data #>> '{notifications,email}' NOT IN ('false', 'off'), true)::boolean AS email,
       COALESCE(data #>> '{notifications,job_finished}' NOT IN ('false', 'off'), true)::boolean AS job_finished
FROM (SELECT @user_id::uuid AS id) u
LEFT JOIN core.user_preferences p ON p.user_id = u.id;

-- name: UpsertNotificationPrefs :exec
INSERT INTO core.notification_preferences (user_id, notification_type, in_app, email, digest, updated_at)
VALUES (@user_id, @notification_type, @in_app, @email, @digest, @updated_at)
ON CONFLICT (user_id, notification_type)
DO UPDATE SET in_app = EXCLUDED.in_app, email = EXCLUDED.email, digest = EXCLUDED.digest, updated_at = EXCLUDED.updated_at;

-- name: ListNotificationPrefsByTypes :many
SELECT notification_type, in_app, email, digest FROM core.notification_preferences
WHERE user_id = @user_id AND notification_type = ANY(@types::text[]);

-- name: UpsertNotificationPrefsBatch :exec
-- One statement for the whole PATCH; the types in @types must be distinct.
INSERT INTO core.notification_preferences (user_id, notification_type, in_app, email, digest, updated_at)
SELECT @user_id::uuid, (@types::text[])[i], (@in_app::bool[])[i], (@email::bool[])[i], (@digest::bool[])[i], @updated_at::timestamptz
FROM generate_series(1, cardinality(@types::text[])) AS i
ON CONFLICT (user_id, notification_type)
DO UPDATE SET in_app = EXCLUDED.in_app, email = EXCLUDED.email, digest = EXCLUDED.digest, updated_at = EXCLUDED.updated_at;

-- name: InsertNotification :exec
INSERT INTO core.notifications (id, user_id, type, title, body, link, data, in_app, is_read, created_at)
VALUES (@id, @user_id, @type, @title, @body, @link, @data, @in_app, false, @created_at);

-- name: GetUserContact :one
SELECT email::text AS email, locale FROM core.users WHERE id = @id;

-- name: GetEmailTemplateTexts :one
SELECT subject, body_text FROM core.email_templates WHERE code = @code AND locale = @locale;

-- name: ListDigestUsers :many
SELECT DISTINCT user_id FROM core.notification_preferences
WHERE digest AND user_id > @after_user_id
ORDER BY user_id
LIMIT @max_rows::int;

-- name: TakeDigestItems :many
-- Marks everything the user's digest covers in one statement (a concurrent run gets no row) and returns the first
-- @max_rows of them, with the total.
WITH taken AS (
    UPDATE core.notifications n SET digest_sent_at = @sent_at::timestamptz
    WHERE n.user_id = @user_id AND n.digest_sent_at IS NULL AND n.created_at >= @since
      AND n.type NOT LIKE 'security.%'
      AND (@include_job_finished::boolean OR n.type <> 'core.job_finished')
      AND n.type IN (SELECT p.notification_type FROM core.notification_preferences p WHERE p.user_id = @user_id AND p.digest)
    RETURNING n.id, n.title, n.link, n.created_at
)
SELECT title, link, count(*) OVER () AS total FROM taken
ORDER BY created_at, id
LIMIT @max_rows::int;

-- name: DeleteNotificationsBefore :execrows
DELETE FROM core.notifications WHERE ctid IN (
    SELECT n.ctid FROM core.notifications n WHERE n.created_at < @cutoff LIMIT @max_rows::int
);

-- name: ListNotifications :many
-- Filters are optional (NULL / empty = no filter); the keyset cursor (after_*) is NULL for the first page.
SELECT id, type, title, body, link, is_read, created_at
FROM core.notifications
WHERE user_id = @user_id AND in_app
  AND (sqlc.narg('is_read')::boolean IS NULL OR is_read = sqlc.narg('is_read')::boolean)
  AND (COALESCE(cardinality(@types::text[]), 0) = 0 OR type = ANY(@types::text[]))
  AND (sqlc.narg('after_created_at')::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg('after_created_at')::timestamptz, sqlc.narg('after_id')::uuid))
ORDER BY created_at DESC, id DESC
LIMIT @max_rows;

-- name: CountNotifications :one
SELECT count(*) FROM core.notifications
WHERE user_id = @user_id AND in_app
  AND (sqlc.narg('is_read')::boolean IS NULL OR is_read = sqlc.narg('is_read')::boolean)
  AND (COALESCE(cardinality(@types::text[]), 0) = 0 OR type = ANY(@types::text[]));

-- name: CountUnread :one
SELECT count(*) FROM core.notifications WHERE user_id = @user_id AND in_app AND is_read = false;

-- name: MarkAllRead :execrows
UPDATE core.notifications SET is_read = true, read_at = @now::timestamptz WHERE user_id = @user_id AND in_app AND is_read = false;

-- name: MarkRead :execrows
UPDATE core.notifications SET is_read = true, read_at = @now::timestamptz
WHERE user_id = @user_id AND in_app AND id = ANY(@ids::uuid[]) AND is_read = false;

-- name: ListEmailTemplates :many
SELECT * FROM core.email_templates ORDER BY code, locale;

-- name: GetEmailTemplateVersion :one
SELECT version FROM core.email_templates WHERE code = @code AND locale = @locale;

-- name: UpsertEmailTemplate :one
-- Replaces only when the stored version equals @expected_version (-1 when the row is new): no row = version conflict.
INSERT INTO core.email_templates AS t (code, locale, subject, body_text, body_html, version, updated_at)
VALUES (@code, @locale, @subject, @body_text, @body_html, 1, @now)
ON CONFLICT (code, locale)
DO UPDATE SET subject = EXCLUDED.subject, body_text = EXCLUDED.body_text, body_html = EXCLUDED.body_html,
              version = t.version + 1, updated_at = EXCLUDED.updated_at
WHERE t.version = @expected_version
RETURNING *;
