-- +goose Up
-- External review #7: go/platform/twophase claims a rollback in a short transaction (state rolling_back) and undoes the
-- external step outside it, so no row lock is held over the network.
ALTER TABLE inventory.pending_ops DROP CONSTRAINT IF EXISTS pending_ops_state_check;
ALTER TABLE inventory.pending_ops ADD CONSTRAINT pending_ops_state_check
    CHECK (state IN ('pending', 'committed', 'rolling_back', 'rolled_back'));
DROP INDEX IF EXISTS inventory.pending_ops_stale;
CREATE INDEX IF NOT EXISTS pending_ops_stale ON inventory.pending_ops (updated_at) WHERE state IN ('pending', 'rolling_back');

-- +goose Down
UPDATE inventory.pending_ops SET state = 'pending' WHERE state = 'rolling_back';
DROP INDEX IF EXISTS inventory.pending_ops_stale;
CREATE INDEX IF NOT EXISTS pending_ops_stale ON inventory.pending_ops (updated_at) WHERE state = 'pending';
ALTER TABLE inventory.pending_ops DROP CONSTRAINT IF EXISTS pending_ops_state_check;
ALTER TABLE inventory.pending_ops ADD CONSTRAINT pending_ops_state_check
    CHECK (state IN ('pending', 'committed', 'rolled_back'));
