-- +goose Up
-- G6: order_by=name|kind|updated_at and the export stream (ORDER BY created_at DESC, id) now walk an index instead of
-- sorting the whole table. Expand-only.
CREATE INDEX IF NOT EXISTS resources_name_sort_idx    ON inventory.resources (name, id);
CREATE INDEX IF NOT EXISTS resources_kind_sort_idx    ON inventory.resources (kind, id);
CREATE INDEX IF NOT EXISTS resources_updated_sort_idx ON inventory.resources (updated_at DESC, id);

-- +goose Down
DROP INDEX IF EXISTS inventory.resources_updated_sort_idx;
DROP INDEX IF EXISTS inventory.resources_kind_sort_idx;
DROP INDEX IF EXISTS inventory.resources_name_sort_idx;
