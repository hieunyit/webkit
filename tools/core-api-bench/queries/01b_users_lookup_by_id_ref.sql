-- name: ref.users.lookup_by_id
-- class: lookup by id
-- role: admin
-- params: user_one
-- note: reference on the base table (migrate role, no view).
SELECT id, name, status FROM core.users WHERE id = $1;
