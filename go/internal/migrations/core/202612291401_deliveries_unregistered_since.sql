-- +goose Up
-- The same as 202612291400_jobs_unregistered_since for event deliveries whose subscription the build does not register.
ALTER TABLE core.event_deliveries ADD COLUMN IF NOT EXISTS unregistered_since timestamptz;

-- +goose Down
ALTER TABLE core.event_deliveries DROP COLUMN IF EXISTS unregistered_since;
