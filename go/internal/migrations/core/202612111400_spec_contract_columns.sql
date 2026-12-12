-- +goose Up
-- Spec UserPreferences.updated_at.
ALTER TABLE core.user_preferences ADD COLUMN IF NOT EXISTS updated_at timestamptz NOT NULL DEFAULT now();

-- Spec ApiToken.prefix: the first 8 characters of the token (empty for tokens issued before this column).
ALTER TABLE core.api_tokens ADD COLUMN IF NOT EXISTS prefix text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE core.api_tokens DROP COLUMN IF EXISTS prefix;
ALTER TABLE core.user_preferences DROP COLUMN IF EXISTS updated_at;
