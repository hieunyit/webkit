-- +goose Up
-- S3: export files are stored as ordered chunks (one row per <= 256 KB) instead of appending to one bytea
-- (file_data || chunk rewrote the whole value on every append: O(N^2) write amplification). Download streams by seq.
-- core.exports.file_data stays for files written before this migration (read as a fallback).
CREATE TABLE IF NOT EXISTS core.exports_chunks (
    export_id uuid   NOT NULL REFERENCES core.exports (id) ON DELETE CASCADE,
    seq       int    NOT NULL,
    data      bytea  NOT NULL,
    PRIMARY KEY (export_id, seq)
);

-- +goose Down
DROP TABLE IF EXISTS core.exports_chunks;
