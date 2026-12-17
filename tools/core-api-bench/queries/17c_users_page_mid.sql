-- name: users_page.keyset_mid
-- class: directory keyset pagination
-- role: corebench
-- params: dir_cursor_name, dir_cursor_id
-- same-as: ref.users_page.keyset_mid
-- note: the page after a cursor in the middle of the directory; cursor = (name, id) of the last row, folded by the function.
SELECT id, name, status, created_at FROM core_api.users_page($1, $2, 50);
