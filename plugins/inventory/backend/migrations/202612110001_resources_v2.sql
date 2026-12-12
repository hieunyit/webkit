-- +goose Up
-- Expand-only: thêm cột, ràng buộc, index (spec 7.1, 7.3). Không đụng schema khác.
-- P5 (plugin): bỏ FK owner_user_id -> lõi; plugin không tham chiếu schema lõi, người phụ trách được kiểm qua
-- core_api.users_public (Deps.Users). Bản cài cũ đã có FK: migration 202612201201 gỡ nó.
ALTER TABLE inventory.resources
    ADD COLUMN IF NOT EXISTS scope_id        uuid,
    ADD COLUMN IF NOT EXISTS archived_at     timestamptz,
    ADD COLUMN IF NOT EXISTS archive_reason  text;

ALTER TABLE inventory.resources
    ADD CONSTRAINT resources_kind_check   CHECK (kind IN ('server', 'database', 'cluster')),
    ADD CONSTRAINT resources_status_check CHECK (status IN ('active', 'archived'));

-- Duy nhất bằng index (partial: tên của tài nguyên đang hoạt động), không kiểm bằng code.
CREATE UNIQUE INDEX IF NOT EXISTS resources_name_active_uq ON inventory.resources (lower(name)) WHERE status = 'active';
-- Danh sách: sắp xếp mặc định + keyset; lọc quyền theo phạm vi; tìm gần đúng; lọc nhãn.
CREATE INDEX IF NOT EXISTS resources_created_idx ON inventory.resources (created_at DESC, id);
CREATE INDEX IF NOT EXISTS resources_scope_idx   ON inventory.resources (scope_id) WHERE scope_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS resources_name_trgm   ON inventory.resources USING gin (name gin_trgm_ops);
CREATE INDEX IF NOT EXISTS resources_labels_gin  ON inventory.resources USING gin (labels);

-- +goose Down
DROP INDEX IF EXISTS inventory.resources_labels_gin;
DROP INDEX IF EXISTS inventory.resources_name_trgm;
DROP INDEX IF EXISTS inventory.resources_scope_idx;
DROP INDEX IF EXISTS inventory.resources_created_idx;
DROP INDEX IF EXISTS inventory.resources_name_active_uq;
ALTER TABLE inventory.resources
    DROP CONSTRAINT IF EXISTS resources_owner_fk,
    DROP CONSTRAINT IF EXISTS resources_status_check,
    DROP CONSTRAINT IF EXISTS resources_kind_check,
    DROP COLUMN IF EXISTS archive_reason,
    DROP COLUMN IF EXISTS archived_at,
    DROP COLUMN IF EXISTS scope_id;
