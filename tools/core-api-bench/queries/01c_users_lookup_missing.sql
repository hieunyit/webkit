-- name: users_public.lookup_missing
-- class: lookup by id (empty result)
-- role: inventory
-- params: user_missing
SELECT id, name, status FROM core_api.users_public WHERE id = $1;
