-- +goose Up
-- R3: Deps.Storage. One row per stored object version; the bytes live in the configured blob store (core.storage_chunks
-- by default, or an S3-compatible bucket keyed by the row id). state: pending (being written, invisible), committed
-- (the visible version of (namespace, key)), deleting (replaced or deleted; storage.reconcile removes the bytes, then
-- the row). A crash between any two steps leaves a pending or deleting row that the reconciler finishes.
CREATE TABLE IF NOT EXISTS core.storage_objects (
    id            uuid        PRIMARY KEY,
    namespace     text        NOT NULL,
    key           text        NOT NULL,
    state         text        NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'committed', 'deleting')),
    size          bigint      NOT NULL DEFAULT 0,
    content_type  text        NOT NULL DEFAULT 'application/octet-stream',
    filename      text        NOT NULL DEFAULT '',
    sha256        text        NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS storage_objects_visible ON core.storage_objects (namespace, key) WHERE state = 'committed';
CREATE INDEX IF NOT EXISTS storage_objects_stale ON core.storage_objects (state, updated_at) WHERE state <> 'committed';

-- Usage counters per namespace, updated in the commit transaction under a row lock (quota check without a race).
CREATE TABLE IF NOT EXISTS core.storage_namespaces (
    namespace text   PRIMARY KEY,
    bytes     bigint NOT NULL DEFAULT 0,
    objects   bigint NOT NULL DEFAULT 0
);

-- Default blob store (storage.backend: db): ordered chunks, like core.exports_chunks.
CREATE TABLE IF NOT EXISTS core.storage_chunks (
    object_id uuid  NOT NULL,
    seq       int   NOT NULL,
    data      bytea NOT NULL,
    PRIMARY KEY (object_id, seq)
);

-- +goose Down
DROP TABLE IF EXISTS core.storage_chunks;
DROP TABLE IF EXISTS core.storage_namespaces;
DROP TABLE IF EXISTS core.storage_objects;
