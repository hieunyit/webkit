-- +goose Up
-- N2: a delivery records when it started running, so a delivery left 'running' (process killed or handler stuck)
-- is reclaimed after the delivery lease instead of blocking forever (and blocking outbox retention).
ALTER TABLE core.event_deliveries ADD COLUMN IF NOT EXISTS started_at timestamptz;
CREATE INDEX IF NOT EXISTS event_deliveries_running ON core.event_deliveries (started_at) WHERE status = 'running';

-- +goose Down
DROP INDEX IF EXISTS core.event_deliveries_running;
ALTER TABLE core.event_deliveries DROP COLUMN IF EXISTS started_at;
