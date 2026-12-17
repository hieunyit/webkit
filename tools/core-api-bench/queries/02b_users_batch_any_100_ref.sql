-- name: ref.users.batch_any_100
-- class: batch 100 ANY
-- role: admin
-- params: user_ids_100
-- compare: set
SELECT id, name, status FROM core.users WHERE id = ANY($1);
