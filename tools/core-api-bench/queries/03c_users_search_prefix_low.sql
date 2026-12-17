-- name: users_public.search_prefix_low
-- class: name search prefix (low selectivity)
-- role: inventory
-- params: search_low
-- same-as: ref.users.search_prefix_low
-- note: what a plugin writes today for a picker: case-insensitive prefix, stable order, LIMIT 20.
SELECT id, name, status FROM core_api.users_public
 WHERE name ILIKE $1 || '%'
 ORDER BY lower(name), id
 LIMIT 20;
