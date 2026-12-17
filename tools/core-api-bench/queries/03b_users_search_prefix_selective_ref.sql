-- name: ref.users.search_prefix_selective
-- class: name search prefix
-- role: admin
-- params: search_selective
SELECT id, name, status FROM core.users
 WHERE name ILIKE $1 || '%'
 ORDER BY lower(name), id
 LIMIT 20;
