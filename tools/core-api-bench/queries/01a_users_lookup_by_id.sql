-- name: users_public.lookup_by_id
-- class: lookup by id
-- role: inventory
-- params: user_one
-- same-as: ref.users.lookup_by_id
-- concurrency: yes
-- note: Deps.Users.Get (pluginiso.Users) shape, through the security-barrier view.
SELECT id, name, status FROM core_api.users_public WHERE id = $1;
