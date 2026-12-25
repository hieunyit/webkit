-- +goose Up
-- A worker that claims a job or delivery whose handler its build does not register puts it back without using an
-- attempt (another replica may run it); unregistered_since is when that first happened, so work no replica runs is
-- failed after jobs.unregistered_fail_after. Cleared when a worker starts the work. Nullable, no default: a catalog
-- change only, no table rewrite.
ALTER TABLE core.jobs ADD COLUMN IF NOT EXISTS unregistered_since timestamptz;
ALTER TABLE core.event_deliveries ADD COLUMN IF NOT EXISTS unregistered_since timestamptz;

-- +goose Down
ALTER TABLE core.event_deliveries DROP COLUMN IF EXISTS unregistered_since;
ALTER TABLE core.jobs DROP COLUMN IF EXISTS unregistered_since;
