-- name: ref.directory.first_page
-- class: directory keyset pagination
-- role: admin
SELECT id, name, status, created_at FROM core.users
 ORDER BY lower(name), id
 LIMIT 50;
