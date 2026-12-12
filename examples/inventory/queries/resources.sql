-- name: GetResource :one
SELECT * FROM inventory.resources WHERE id = $1;

-- name: GetResourceForUpdate :one
SELECT * FROM inventory.resources WHERE id = $1 FOR UPDATE;

-- name: GetResourceScope :one
SELECT scope_id FROM inventory.resources WHERE id = $1;

-- name: InsertResource :one
INSERT INTO inventory.resources (id, name, kind, status, owner_user_id, scope_id, labels, version, created_at, updated_at)
VALUES ($1, $2, $3, 'active', $4, $5, $6, 1, $7, $7)
RETURNING *;

-- name: UpdateResource :one
-- Optimistic concurrency: no row comes back when the version moved on.
UPDATE inventory.resources
SET name = $2, owner_user_id = $3, labels = $4, status = $5, archived_at = $6, archive_reason = $7,
    version = version + 1, updated_at = $8
WHERE id = $1 AND version = $9
RETURNING *;

-- name: GetActiveResourceIDByName :one
SELECT id FROM inventory.resources WHERE lower(name) = lower($1) AND status = 'active';

-- name: SearchResources :many
SELECT id, name, kind FROM inventory.resources
WHERE status = 'active' AND name ILIKE @pattern::text ESCAPE '\'
  AND (@all_scopes::bool OR scope_id = ANY(@scope_ids::uuid[]))
ORDER BY name, id
LIMIT @max_rows;

-- name: CountActiveOwned :one
SELECT count(*) FROM inventory.resources WHERE owner_user_id = $1 AND status = 'active';

-- name: TransferOwned :many
UPDATE inventory.resources SET owner_user_id = @to_user, version = version + 1, updated_at = @now
WHERE owner_user_id = @from_user AND status = 'active'
RETURNING id;

-- name: GetActiveResourceByName :one
SELECT * FROM inventory.resources WHERE lower(name) = lower(@name::text) AND status = 'active';

-- name: ListOwnedResources :many
SELECT * FROM inventory.resources WHERE owner_user_id = $1 ORDER BY created_at, id;

-- name: GetResourceScopes :many
-- Permission scope of many resources in one query (bulk actions, J1).
SELECT id, scope_id FROM inventory.resources WHERE id = ANY(@ids::uuid[]);

-- name: DeleteResource :execrows
DELETE FROM inventory.resources WHERE id = $1;
