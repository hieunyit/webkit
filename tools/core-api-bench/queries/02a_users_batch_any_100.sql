-- name: users_public.batch_any_100
-- class: batch 100 ANY
-- role: inventory
-- params: user_ids_100
-- compare: set
-- same-as: ref.users.batch_any_100
-- concurrency: yes
-- note: Deps.Users.GetMany shape (id = ANY($1)).
SELECT id, name, status FROM core_api.users_public WHERE id = ANY($1);
