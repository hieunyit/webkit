-- name: SearchUsers :many
-- The email only takes part in matching and ranking when the caller may see it (@with_email), otherwise hit/miss
-- would be an oracle for the hidden address (SECREV L5).
-- Q1: the candidates are bounded before ranking. Each branch walks a GiST trigram index in similarity order
-- (KNN, ORDER BY <->) and stops after @candidates rows, so a common query ("nguyen": 10k matching users) ranks ~100
-- rows instead of computing two similarities for every match (EXPLAIN 104-277 ms -> 39-65 ms at 50k users). The
-- best @max_rows by GREATEST(name, email) similarity are among the best of each branch; only rows tied at the cut can
-- differ from a full sort.
WITH c AS (
	(SELECT u.id FROM core.users u
	 WHERE u.name % @q::text OR u.name ILIKE @pattern::text
	 ORDER BY u.name <-> @q::text LIMIT @candidates::int)
	UNION
	(SELECT u.id FROM core.users u
	 WHERE @with_email::bool AND u.email::text ILIKE @pattern::text
	 ORDER BY u.email::text <-> @q::text LIMIT @candidates::int)
)
SELECT u.id, u.name, u.email::text AS email,
       GREATEST(similarity(u.name, @q::text), CASE WHEN @with_email::bool THEN similarity(u.email::text, @q::text) ELSE 0 END)::float8 AS score
FROM core.users u JOIN c ON c.id = u.id
ORDER BY score DESC, u.name ASC
LIMIT @max_rows;

-- name: SearchGroups :many
-- Q1: on lower(name), the expression of groups_name_trgm (pg_trgm folds case, so similarity and ILIKE are unchanged);
-- on the bare column the trigram index was never used.
SELECT id, name, similarity(lower(name), lower(@q::text))::float8 AS score
FROM core.groups
WHERE lower(name) % lower(@q::text) OR lower(name) ILIKE @pattern::text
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
