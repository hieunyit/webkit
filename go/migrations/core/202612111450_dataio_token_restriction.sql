-- +goose Up
-- SECREV L6: an import/export created with an API token runs later, in a job, as its owner. The token's permissions
-- and scope are snapshotted here and re-applied when the job runs (NULL = created by a session, no token limit).
ALTER TABLE core.imports ADD COLUMN IF NOT EXISTS token_restriction jsonb;
ALTER TABLE core.exports ADD COLUMN IF NOT EXISTS token_restriction jsonb;

-- +goose Down
ALTER TABLE core.exports DROP COLUMN IF EXISTS token_restriction;
ALTER TABLE core.imports DROP COLUMN IF EXISTS token_restriction;
