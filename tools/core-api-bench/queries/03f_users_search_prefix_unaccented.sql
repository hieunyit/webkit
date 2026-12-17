-- name: users_public.search_prefix_unaccented
-- class: name search prefix (unaccented input)
-- role: inventory
-- params: search_unaccented

-- note: what a plugin writes today for a picker: case-insensitive prefix, stable order, LIMIT 20.
SELECT id, name, status FROM core_api.users_public
 WHERE name ILIKE $1 || '%'
 ORDER BY lower(name), id
 LIMIT 20;
