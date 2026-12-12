-- +goose Up
-- R3: file attachments of a resource (bytes in Deps.Storage, key attachments/<resource_id>/<attachment_id>).
-- status: pending (upload in flight, invisible), committed, deleting (the delete saga removes the object, then the row).
CREATE TABLE IF NOT EXISTS inventory.attachments (
    id           uuid        PRIMARY KEY,
    resource_id  uuid        NOT NULL REFERENCES inventory.resources (id) ON DELETE CASCADE,
    storage_key  text        NOT NULL UNIQUE,
    filename     text        NOT NULL DEFAULT '',
    content_type text        NOT NULL DEFAULT 'application/octet-stream',
    size         bigint      NOT NULL DEFAULT 0,
    sha256       text        NOT NULL DEFAULT '',
    status       text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'committed', 'deleting')),
    created_by   uuid,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS attachments_resource ON inventory.attachments (resource_id, created_at);

-- go/platform/twophase operations table (twophase.Schema("inventory.pending_ops")).
CREATE TABLE IF NOT EXISTS inventory.pending_ops (
    id         uuid        PRIMARY KEY,
    kind       text        NOT NULL,
    idem_key   text        NOT NULL,
    state      text        NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'committed', 'rolled_back')),
    payload    jsonb       NOT NULL DEFAULT '{}',
    attempts   int         NOT NULL DEFAULT 0,
    last_error text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (kind, idem_key)
);
CREATE INDEX IF NOT EXISTS pending_ops_stale ON inventory.pending_ops (updated_at) WHERE state = 'pending';

-- +goose Down
DROP TABLE IF EXISTS inventory.pending_ops;
DROP TABLE IF EXISTS inventory.attachments;
