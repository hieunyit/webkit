-- +goose Up
-- SEC-06: the SMTP password lives only in WEBKIT_SMTP_URL (env). Remove any plaintext password stored by older versions.
UPDATE core.system_settings SET value = value - 'password' WHERE key = 'core.smtp' AND value ? 'password';

-- +goose Down
SELECT 1;
