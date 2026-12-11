-- +goose Up
-- Optimistic-concurrency version for API tokens, so an admin revoking a token (DELETE /users/{id}/api-tokens/{token_id})
-- sends If-Match like every other mutable resource. Bumped on revocation; last_used_at updates do not change it.
ALTER TABLE core.api_tokens ADD COLUMN IF NOT EXISTS version bigint NOT NULL DEFAULT 1;

-- +goose Down
ALTER TABLE core.api_tokens DROP COLUMN IF EXISTS version;
