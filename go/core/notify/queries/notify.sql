-- name: GetNotificationPrefs :one
SELECT in_app, email, digest FROM core.notification_preferences
WHERE user_id = @user_id AND notification_type = @notification_type;

-- name: UpsertNotificationPrefs :exec
INSERT INTO core.notification_preferences (user_id, notification_type, in_app, email, digest, updated_at)
VALUES (@user_id, @notification_type, @in_app, @email, @digest, @updated_at)
ON CONFLICT (user_id, notification_type)
DO UPDATE SET in_app = EXCLUDED.in_app, email = EXCLUDED.email, digest = EXCLUDED.digest, updated_at = EXCLUDED.updated_at;

-- name: InsertNotification :exec
INSERT INTO core.notifications (id, user_id, type, title, body, link, data, is_read, created_at)
VALUES (@id, @user_id, @type, @title, @body, @link, @data, false, @created_at);

-- name: GetUserContact :one
SELECT email::text AS email, locale FROM core.users WHERE id = @id;

-- name: GetEmailTemplateTexts :one
SELECT subject, body_text FROM core.email_templates WHERE code = @code AND locale = @locale;

-- name: ListDigestCandidates :many
SELECT n.id, n.user_id, n.type, n.title, n.body, n.link
FROM core.notifications n
JOIN core.notification_preferences p
  ON p.user_id = n.user_id AND p.notification_type = n.type AND p.digest = true
WHERE n.digest_sent_at IS NULL AND n.created_at >= @since
ORDER BY n.user_id, n.created_at ASC;

-- name: MarkDigestSent :exec
UPDATE core.notifications SET digest_sent_at = @sent_at::timestamptz WHERE id = ANY(@ids::uuid[]);

-- name: DeleteNotificationsBefore :execrows
DELETE FROM core.notifications WHERE created_at < @cutoff;

-- name: ListNotifications :many
-- Filters are optional (NULL / empty = no filter); the keyset cursor (after_*) is NULL for the first page.
SELECT id, user_id, type, title, body, link, data, is_read, read_at, created_at
FROM core.notifications
WHERE user_id = @user_id
  AND (sqlc.narg('is_read')::boolean IS NULL OR is_read = sqlc.narg('is_read')::boolean)
  AND (COALESCE(cardinality(@types::text[]), 0) = 0 OR type = ANY(@types::text[]))
  AND (sqlc.narg('after_created_at')::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg('after_created_at')::timestamptz, sqlc.narg('after_id')::uuid))
ORDER BY created_at DESC, id DESC
LIMIT @max_rows;

-- name: CountNotifications :one
SELECT count(*) FROM core.notifications
WHERE user_id = @user_id
  AND (sqlc.narg('is_read')::boolean IS NULL OR is_read = sqlc.narg('is_read')::boolean)
  AND (COALESCE(cardinality(@types::text[]), 0) = 0 OR type = ANY(@types::text[]));

-- name: CountUnread :one
SELECT count(*) FROM core.notifications WHERE user_id = @user_id AND is_read = false;

-- name: MarkAllRead :execrows
UPDATE core.notifications SET is_read = true, read_at = @now::timestamptz WHERE user_id = @user_id AND is_read = false;

-- name: MarkRead :execrows
UPDATE core.notifications SET is_read = true, read_at = @now::timestamptz
WHERE user_id = @user_id AND id = ANY(@ids::uuid[]) AND is_read = false;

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
