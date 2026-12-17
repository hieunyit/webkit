-- name: ref.directory.keyset_mid
-- class: directory keyset pagination
-- role: admin
-- params: dir_cursor_name, dir_cursor_id
SELECT id, name, status, created_at FROM core.users
 WHERE (lower(name), id) > ($1, $2)
 ORDER BY lower(name), id
 LIMIT 50;
