-- name: users_public.search_prefix_selective
-- class: name search prefix
-- role: inventory
-- params: search_selective
-- concurrency: yes
-- same-as: ref.users.search_prefix_selective
-- note: what a plugin writes today for a picker: case-insensitive prefix, stable order, LIMIT 20.
SELECT id, name, status FROM core_api.users_public
 WHERE name ILIKE $1 || '%'
 ORDER BY lower(name), id
 LIMIT 20;
