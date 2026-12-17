-- name: users_directory.keyset_mid
-- class: directory keyset pagination
-- role: corebench
-- params: dir_cursor_name, dir_cursor_id
-- same-as: ref.directory.keyset_mid
-- note: the page after a cursor in the middle of the directory (keyset on (lower(name), id)).
SELECT id, name, status, created_at FROM core_api.users_directory
 WHERE (lower(name), id) > ($1, $2)
 ORDER BY lower(name), id
 LIMIT 50;
