-- +goose Up
-- Pre-merge review T-5: an in-flight replacement writes against the size of the version it replaces without reserving
-- it. The row now records that credit, so it turns into a reservation when that version is deleted or shrinks.
ALTER TABLE core.storage_objects ADD COLUMN IF NOT EXISTS credit bigint NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE core.storage_objects DROP COLUMN IF EXISTS credit;
