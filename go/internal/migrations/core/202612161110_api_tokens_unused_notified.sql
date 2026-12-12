-- +goose Up
-- N2 / IAM-11: when the daily unused-token report last notified the owner about this token, so a token is reported
-- once per idle period (again only after it was used and went idle again).
ALTER TABLE core.api_tokens ADD COLUMN IF NOT EXISTS unused_notified_at timestamptz;

-- +goose Down
ALTER TABLE core.api_tokens DROP COLUMN IF EXISTS unused_notified_at;
