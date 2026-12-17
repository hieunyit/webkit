-- name: ref.directory.newest_first
-- class: newest-first page
-- role: admin
SELECT id, name, status, created_at FROM core.users
 ORDER BY created_at DESC, id
 LIMIT 50;
