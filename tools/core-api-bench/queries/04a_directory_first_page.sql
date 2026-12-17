-- name: users_directory.first_page
-- class: directory keyset pagination
-- role: corebench
-- same-as: ref.directory.first_page
SELECT id, name, status, created_at FROM core_api.users_directory
 ORDER BY lower(name), id
 LIMIT 50;
