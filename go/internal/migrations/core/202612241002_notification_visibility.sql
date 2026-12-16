-- +goose Up
ALTER TABLE core.notifications ADD COLUMN in_app boolean NOT NULL DEFAULT true;

-- +goose Down
DELETE FROM core.notifications WHERE NOT in_app;
ALTER TABLE core.notifications DROP COLUMN in_app;
