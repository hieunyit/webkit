-- +goose Up
-- Optimistic-concurrency version (spec 5.1: If-Match on every state-changing call) for rows that had none.
ALTER TABLE core.jobs ADD COLUMN IF NOT EXISTS version bigint NOT NULL DEFAULT 1;
ALTER TABLE core.identities ADD COLUMN IF NOT EXISTS version bigint NOT NULL DEFAULT 1;
ALTER TABLE core.idp_group_mappings ADD COLUMN IF NOT EXISTS version bigint NOT NULL DEFAULT 1;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION core.bump_row_version() RETURNS trigger AS $$
BEGIN
  NEW.version := OLD.version + 1;
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER jobs_bump_version BEFORE UPDATE ON core.jobs
  FOR EACH ROW EXECUTE FUNCTION core.bump_row_version();

-- +goose Down
DROP TRIGGER IF EXISTS jobs_bump_version ON core.jobs;
DROP FUNCTION IF EXISTS core.bump_row_version();
ALTER TABLE core.idp_group_mappings DROP COLUMN IF EXISTS version;
ALTER TABLE core.identities DROP COLUMN IF EXISTS version;
ALTER TABLE core.jobs DROP COLUMN IF EXISTS version;
