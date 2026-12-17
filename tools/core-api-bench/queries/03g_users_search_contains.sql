-- name: users_public.search_contains
-- class: name search contains
-- role: inventory
-- params: search_contains
-- same-as: ref.users.search_contains
SELECT id, name, status FROM core_api.users_public
 WHERE name ILIKE '%' || $1 || '%'
 ORDER BY lower(name), id
 LIMIT 20;
