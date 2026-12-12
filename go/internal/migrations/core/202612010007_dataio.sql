-- +goose Up
CREATE TABLE core.imports (
    id             uuid PRIMARY KEY,
    kind           text NOT NULL,
    mode           text NOT NULL CHECK (mode IN ('create_only','upsert')),
    scope_module   text,
    scope_kind     text,
    scope_id       uuid,
    params         jsonb NOT NULL DEFAULT '{}',
    filename       text NOT NULL DEFAULT '',
    file_size      bigint NOT NULL DEFAULT 0,
    content_sha256 text NOT NULL DEFAULT '',
    status         text NOT NULL DEFAULT 'validating' CHECK (status IN ('validating','ready','committing','succeeded','failed','cancelled','expired')),
    to_create      int NOT NULL DEFAULT 0,
    to_update      int NOT NULL DEFAULT 0,
    unchanged      int NOT NULL DEFAULT 0,
    errors_count   int NOT NULL DEFAULT 0,
    batch_id       uuid,
    snapshot_hash  text NOT NULL DEFAULT '',
    last_error     jsonb,
    version        bigint NOT NULL DEFAULT 1,
    created_by     uuid NOT NULL,
    expires_at     timestamptz NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX imports_list ON core.imports (created_at DESC, id DESC);
CREATE INDEX imports_creator ON core.imports (created_by, created_at DESC);
CREATE INDEX imports_expires ON core.imports (expires_at);

CREATE TABLE core.import_rows (
    import_id uuid NOT NULL REFERENCES core.imports(id) ON DELETE CASCADE,
    line      int NOT NULL,
    status    text NOT NULL CHECK (status IN ('create','update','unchanged','error')),
    target_id uuid,
    raw_data  jsonb NOT NULL DEFAULT '{}',
    changes   jsonb NOT NULL DEFAULT '[]',
    errors    jsonb NOT NULL DEFAULT '[]',
    PRIMARY KEY (import_id, line)
);
CREATE INDEX import_rows_status ON core.import_rows (import_id, status, line);

CREATE TABLE core.exports (
    id              uuid PRIMARY KEY,
    kind            text NOT NULL,
    format          text NOT NULL CHECK (format IN ('csv','json')),
    filter          jsonb NOT NULL DEFAULT '{}',
    escape_formulas bool NOT NULL DEFAULT true,
    status          text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','succeeded','failed','expired')),
    row_count       int NOT NULL DEFAULT 0,
    content_type    text NOT NULL DEFAULT '',
    filename        text NOT NULL DEFAULT '',
    file_data       bytea,
    file_size       bigint NOT NULL DEFAULT 0,
    last_error      jsonb,
    created_by      uuid NOT NULL,
    expires_at      timestamptz NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX exports_creator ON core.exports (created_by, created_at DESC, id DESC);
CREATE INDEX exports_expires ON core.exports (expires_at);

-- +goose Down
DROP TABLE IF EXISTS core.exports;
DROP TABLE IF EXISTS core.import_rows;
DROP TABLE IF EXISTS core.imports;
