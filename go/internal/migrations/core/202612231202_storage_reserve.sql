-- +goose Up
-- R3 review (PSR3 #1): bytes and objects of in-flight uploads are reserved against the quota before streaming, under
-- the namespace row lock, and given back when the version commits or is discarded. A pending row carries its own
-- reservation so the reconciler can release it after a crash.
ALTER TABLE core.storage_namespaces ADD COLUMN IF NOT EXISTS reserved_bytes bigint NOT NULL DEFAULT 0;
ALTER TABLE core.storage_namespaces ADD COLUMN IF NOT EXISTS reserved_objects bigint NOT NULL DEFAULT 0;
ALTER TABLE core.storage_objects ADD COLUMN IF NOT EXISTS reserved bigint NOT NULL DEFAULT 0;
ALTER TABLE core.storage_objects ADD COLUMN IF NOT EXISTS reserved_objects int NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE core.storage_objects DROP COLUMN IF EXISTS reserved_objects;
ALTER TABLE core.storage_objects DROP COLUMN IF EXISTS reserved;
ALTER TABLE core.storage_namespaces DROP COLUMN IF EXISTS reserved_objects;
ALTER TABLE core.storage_namespaces DROP COLUMN IF EXISTS reserved_bytes;
