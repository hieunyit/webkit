-- +goose Up
ALTER TABLE core.storage_objects DROP CONSTRAINT storage_objects_state_check,
    ADD CHECK (state IN ('pending', 'committed', 'deleting', 'sealed'));

-- A seal owns the same unique slot as a visible version. Even an older replica trying
-- to publish a pending UUID cannot commit while this row exists.
DROP INDEX core.storage_objects_visible;
CREATE UNIQUE INDEX storage_objects_published_or_sealed ON core.storage_objects (namespace, key)
    WHERE state IN ('committed', 'sealed');
DROP INDEX core.storage_objects_stale;
CREATE INDEX storage_objects_stale ON core.storage_objects (state, updated_at)
    WHERE state IN ('pending', 'deleting');

-- +goose Down
-- Refuse the downgrade if there are durable seals to preserve.
ALTER TABLE core.storage_objects DROP CONSTRAINT storage_objects_state_check,
    ADD CHECK (state IN ('pending', 'committed', 'deleting'));
DROP INDEX core.storage_objects_published_or_sealed;
CREATE UNIQUE INDEX storage_objects_visible ON core.storage_objects (namespace, key) WHERE state = 'committed';
DROP INDEX core.storage_objects_stale;
CREATE INDEX storage_objects_stale ON core.storage_objects (state, updated_at) WHERE state <> 'committed';
