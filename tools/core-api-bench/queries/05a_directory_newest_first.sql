-- name: users_directory.newest_first
-- class: newest-first page
-- role: corebench
-- same-as: ref.directory.newest_first
-- note: order of the core index users_created_idx (created_at DESC, id).
SELECT id, name, status, created_at FROM core_api.users_directory
 ORDER BY created_at DESC, id
 LIMIT 50;
