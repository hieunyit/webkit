-- +goose Up
-- Custom fields (attributes) and the index of the default sort. Every object is qualified with the schema dxfix:
-- the server refuses any other migration of a plugin.
ALTER TABLE dxfix.dxfix ADD COLUMN attributes jsonb NOT NULL DEFAULT '{}'::jsonb;
-- The user who created the record (core user id; no foreign key: core.* is out of reach of the plugin role).
ALTER TABLE dxfix.dxfix ADD COLUMN owner_id uuid;
CREATE INDEX IF NOT EXISTS dxfix_created_idx ON dxfix.dxfix (created_at DESC, id);

-- +goose Down
DROP INDEX IF EXISTS dxfix.dxfix_created_idx;
ALTER TABLE dxfix.dxfix DROP COLUMN owner_id;
ALTER TABLE dxfix.dxfix DROP COLUMN attributes;
