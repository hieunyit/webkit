-- +goose Up
-- A worker that claims a job whose handler its build does not register puts it back without using an attempt
-- (another replica may run it); unregistered_since is when that first happened, so work no replica runs is failed
-- after jobs.unregistered_fail_after. Cleared when a worker starts the job. Nullable, no default: a catalog change
-- only, no table rewrite. One table per migration, so the ACCESS EXCLUSIVE lock of core.jobs is not held while the
-- next ALTER waits for core.event_deliveries.
ALTER TABLE core.jobs ADD COLUMN IF NOT EXISTS unregistered_since timestamptz;

-- +goose Down
ALTER TABLE core.jobs DROP COLUMN IF EXISTS unregistered_since;
