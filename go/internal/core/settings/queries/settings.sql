-- name: GetSettingValue :one
SELECT value FROM core.system_settings WHERE key = @key;

-- name: ListSettings :many
SELECT key, value FROM core.system_settings;

-- name: GetSettingsVersion :one
SELECT version FROM core.system_settings_meta WHERE id = 1;

-- name: BumpSettingsVersion :execrows
UPDATE core.system_settings_meta SET version = version + 1, updated_at = @now
WHERE id = 1 AND version = @version;

-- name: UpsertSetting :exec
INSERT INTO core.system_settings (key, value, updated_by, updated_at)
VALUES (@key, @value, @updated_by, @updated_at)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at;

-- name: DeleteSetting :exec
DELETE FROM core.system_settings WHERE key = @key;

-- name: GetElevatedUntil :one
SELECT elevated_until FROM core.sessions
WHERE user_id = @user_id AND state = 'active' AND elevated_until > @now::timestamptz
LIMIT 1;
