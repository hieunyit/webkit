-- name: GetImportForValidation :one
SELECT kind, mode, scope_module, scope_kind, scope_id, params, created_by, token_restriction
FROM core.imports WHERE id = @id AND status = 'validating';

-- name: GetImportForCommit :one
SELECT kind, mode, snapshot_hash, scope_module, scope_kind, scope_id, params, created_by, token_restriction
FROM core.imports WHERE id = @id AND status = 'committing';

-- name: ListImportRawRows :many
SELECT line, status, raw_data FROM core.import_rows WHERE import_id = @import_id ORDER BY line ASC;

-- name: MarkImportRowsValidated :exec
-- P3a: one UPDATE for every row of the import (was one per row). errors is '[]' for non-error rows.
UPDATE core.import_rows r SET status = u.status, errors = u.errors::jsonb
FROM (SELECT unnest(@lines::int[]) AS line, unnest(@statuses::text[]) AS status, unnest(@errors::text[]) AS errors) u
WHERE r.import_id = @import_id AND r.line = u.line;

-- name: MarkImportReady :exec
UPDATE core.imports
SET status = 'ready', to_create = @to_create, to_update = @to_update, unchanged = @unchanged, errors_count = @errors_count,
    snapshot_hash = @snapshot_hash, version = version + 1, updated_at = @now::timestamptz
WHERE id = @id AND status = 'validating';

-- name: MarkImportSucceeded :exec
UPDATE core.imports SET status = 'succeeded', batch_id = @batch_id, version = version + 1, updated_at = @now WHERE id = @id;

-- name: MarkImportFailed :exec
UPDATE core.imports SET status = 'failed', last_error = @last_error, version = version + 1, updated_at = @now WHERE id = @id;

-- name: StartExport :one
UPDATE core.exports SET status = 'running', updated_at = @now
WHERE id = @id AND status = 'queued'
RETURNING kind, format, filter, escape_formulas, created_by, token_restriction;

-- name: MarkExportSucceeded :exec
UPDATE core.exports
SET status = 'succeeded', row_count = @row_count, content_type = @content_type, filename = @filename,
    file_size = @file_size, updated_at = @now
WHERE id = @id;

-- name: AppendExportChunk :exec
-- The export file is written in bounded chunks (never one in-memory blob); file_data is NULL until the first chunk.
UPDATE core.exports SET file_data = COALESCE(file_data, ''::bytea) || @chunk::bytea WHERE id = @id;

-- name: ReadExportChunk :one
SELECT substring(file_data FROM @off::int FOR @len::int)::bytea AS chunk FROM core.exports WHERE id = @id;

-- name: MarkExportFailed :exec
UPDATE core.exports SET status = 'failed', last_error = @last_error, file_data = NULL, updated_at = @now WHERE id = @id;

-- name: ExpireImports :execrows
UPDATE core.imports SET status = 'expired', updated_at = @now::timestamptz
WHERE expires_at < @now::timestamptz AND status IN ('validating','ready');

-- name: PurgeImportRows :execrows
-- CSV-01 / 7.4: the parsed row data goes as soon as the import expires (not RetentionTTL later). An import still
-- committing keeps its rows until the commit ends; the next run purges them.
DELETE FROM core.import_rows WHERE import_id IN (
  SELECT id FROM core.imports WHERE expires_at < @now::timestamptz AND status <> 'committing'
);

-- name: ExpireExports :execrows
-- skip: exports whose stored file could not be deleted (FileStore.Delete failed); they stay unexpired so the next
-- retention run retries the file (P6).
WITH gone AS (
  DELETE FROM core.exports_chunks WHERE export_id IN (SELECT id FROM core.exports WHERE expires_at < @now::timestamptz AND status <> 'expired'
    AND id <> ALL(@skip::uuid[]))
)
UPDATE core.exports SET status = 'expired', file_data = NULL, updated_at = @now::timestamptz
WHERE expires_at < @now::timestamptz AND status <> 'expired' AND id <> ALL(@skip::uuid[]);

-- name: PurgeExports :execrows
DELETE FROM core.exports WHERE expires_at < @purge_before AND id <> ALL(@skip::uuid[]);

-- name: InsertImport :exec
INSERT INTO core.imports
    (id, kind, mode, scope_module, scope_kind, scope_id, params, filename, file_size, content_sha256,
     status, version, created_by, token_restriction, expires_at, created_at, updated_at)
VALUES (@id, @kind, @mode, @scope_module, @scope_kind, @scope_id, @params, @filename, @file_size, @content_sha256,
        'validating', 1, @created_by, @token_restriction, @expires_at, @now, @now);

-- name: InsertImportRows :copyfrom
-- P3a: all staged rows go in with one COPY (pgx CopyFrom) instead of one INSERT per row.
INSERT INTO core.import_rows (import_id, line, status, raw_data) VALUES (@import_id, @line, @status, @raw_data);

-- name: GetImport :one
SELECT id, kind, mode, scope_module, scope_kind, scope_id, filename, file_size, status,
       to_create, to_update, unchanged, errors_count, batch_id, last_error, version,
       created_by, expires_at, created_at, updated_at
FROM core.imports WHERE id = @id;

-- name: GetImportSnapshot :one
SELECT snapshot_hash, params FROM core.imports WHERE id = @id;

-- name: ListImports :many
-- Optional filters (NULL / empty = no filter); keyset cursor on (created_at DESC, id DESC), after_* NULL on the first page.
SELECT id, kind, mode, scope_module, scope_kind, scope_id, filename, file_size, status,
       to_create, to_update, unchanged, errors_count, batch_id, last_error, version,
       created_by, expires_at, created_at, updated_at
FROM core.imports
WHERE (sqlc.narg('created_by')::uuid IS NULL OR created_by = sqlc.narg('created_by')::uuid)
  AND (COALESCE(cardinality(@statuses::text[]), 0) = 0 OR status = ANY(@statuses::text[]))
  AND (@kind::text = '' OR kind = @kind)
  AND (sqlc.narg('after_created_at')::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg('after_created_at')::timestamptz, sqlc.narg('after_id')::uuid))
ORDER BY created_at DESC, id DESC
LIMIT @max_rows;

-- name: ListImportRows :many
-- Keyset on line (unique per import); after_line is 0 on the first page.
SELECT line, status, target_id, changes, errors
FROM core.import_rows
WHERE import_id = @import_id
  AND (COALESCE(cardinality(@statuses::text[]), 0) = 0 OR status = ANY(@statuses::text[]))
  AND line > @after_line::int
ORDER BY line ASC
LIMIT @max_rows;

-- name: CommitImportStart :execrows
UPDATE core.imports SET status = 'committing', version = version + 1, updated_at = @now
WHERE id = @id AND status = 'ready' AND version = @version;

-- name: CancelImport :execrows
UPDATE core.imports SET status = 'cancelled', version = version + 1, updated_at = @now
WHERE id = @id AND status IN ('validating','ready') AND version = @version;

-- name: InsertExport :exec
INSERT INTO core.exports (id, kind, format, filter, escape_formulas, status, created_by, token_restriction, expires_at, created_at, updated_at)
VALUES (@id, @kind, @format, @filter, @escape_formulas, 'queued', @created_by, @token_restriction, @expires_at, @now, @now);

-- name: GetExport :one
SELECT id, kind, format, escape_formulas, status, row_count, filename, file_size, last_error,
       created_by, expires_at, created_at, updated_at
FROM core.exports WHERE id = @id;

-- name: ListExports :many
SELECT id, kind, format, escape_formulas, status, row_count, filename, file_size, last_error,
       created_by, expires_at, created_at, updated_at
FROM core.exports
WHERE created_by = @created_by AND kind = ANY(@kinds::text[])
  AND (sqlc.narg('after_created_at')::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg('after_created_at')::timestamptz, sqlc.narg('after_id')::uuid))
ORDER BY created_at DESC, id DESC
LIMIT @max_rows;

-- name: GetExportFile :one
SELECT kind, status, content_type, filename, file_size, created_by, expires_at FROM core.exports WHERE id = @id;

-- name: ImportActorStillValid :one
-- EXT M6: at commit the creator must not have been locked/disabled meanwhile (user or service account) and, when the
-- import was created with an API token, that token must be neither revoked nor expired.
SELECT (NOT EXISTS(SELECT 1 FROM core.users u WHERE u.id = @user_id AND u.status <> 'active')
        AND NOT EXISTS(SELECT 1 FROM core.service_accounts sa WHERE sa.id = @user_id AND sa.status <> 'active')
        AND (sqlc.narg(token_id)::uuid IS NULL OR EXISTS(
            SELECT 1 FROM core.api_tokens t WHERE t.id = sqlc.narg(token_id)::uuid AND t.revoked_at IS NULL AND t.expires_at > @now::timestamptz)))::boolean
   AS ok;

-- name: GetImportTokenRestriction :one
SELECT token_restriction FROM core.imports WHERE id = @id;
