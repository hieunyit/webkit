-- +goose Up
-- IAM-11: the inactivity lock counted from the last sign-in only. Somebody unlocked or re-enabled after a long absence
-- was locked again by the next nightly run unless they signed in the same day. The clock restarts at reactivation.
ALTER TABLE core.users ADD COLUMN IF NOT EXISTS reactivated_at timestamptz;

-- +goose Down
ALTER TABLE core.users DROP COLUMN IF EXISTS reactivated_at;
