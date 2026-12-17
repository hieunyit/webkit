-- name: ref.users_page.first_page
-- class: directory keyset pagination
-- role: admin
SELECT id, name, status, created_at FROM core.users
 ORDER BY core.name_fold(name) COLLATE "C", id
 LIMIT 50;
