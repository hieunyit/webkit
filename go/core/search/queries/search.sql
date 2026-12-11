-- name: SearchUsers :many
-- The email only takes part in matching and ranking when the caller may see it (@with_email), otherwise hit/miss
-- would be an oracle for the hidden address (SECREV L5).
SELECT id, name, email::text AS email,
       GREATEST(similarity(name, @q::text), CASE WHEN @with_email::bool THEN similarity(email::text, @q::text) ELSE 0 END)::float8 AS score
FROM core.users
WHERE name % @q::text OR name ILIKE @pattern::text OR (@with_email::bool AND email::text ILIKE @pattern::text)
ORDER BY score DESC, name ASC
LIMIT @max_rows;

-- name: SearchGroups :many
SELECT id, name, similarity(name, @q::text)::float8 AS score
FROM core.groups
WHERE name % @q::text OR name ILIKE @pattern::text
ORDER BY score DESC, name ASC
LIMIT @max_rows;

-- name: ListSavedFilters :many
SELECT * FROM core.saved_filters
WHERE (owner_user_id = @me OR is_shared = true) AND (@target::text = '' OR target = @target)
ORDER BY (owner_user_id = @me) DESC, name ASC;

-- name: InsertSavedFilter :one
INSERT INTO core.saved_filters (id, owner_user_id, name, target, query, is_shared, version, created_at, updated_at)
VALUES (@id, @owner_user_id, @name, @target, @query, @is_shared, 1, @now, @now)
RETURNING *;

-- name: GetSavedFilterIDByName :one
SELECT id FROM core.saved_filters WHERE owner_user_id = @owner_user_id AND target = @target AND name = @name;

-- name: GetSavedFilter :one
SELECT * FROM core.saved_filters WHERE id = @id;

-- name: UpdateSavedFilter :one
UPDATE core.saved_filters
SET name = @name, query = @query, is_shared = @is_shared, version = version + 1, updated_at = @now
WHERE id = @id AND version = @version
RETURNING version, updated_at;

-- name: DeleteSavedFilter :execrows
DELETE FROM core.saved_filters WHERE id = @id AND version = @version;
