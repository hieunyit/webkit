-- name: ref.users.search_contains
-- class: name search contains
-- role: admin
-- params: search_contains
SELECT id, name, status FROM core.users
 WHERE name ILIKE '%' || $1 || '%'
 ORDER BY lower(name), id
 LIMIT 20;
