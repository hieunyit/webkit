-- name: ref.users_page.keyset_mid
-- class: directory keyset pagination
-- role: admin
-- params: dir_cursor_name, dir_cursor_id
SELECT id, name, status, created_at FROM core.users
 WHERE (core.name_fold(name) COLLATE "C", id) > (core.name_fold($1) COLLATE "C", $2::uuid)
 ORDER BY core.name_fold(name) COLLATE "C", id
 LIMIT 50;
