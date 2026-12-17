-- name: group_members_public.groups_of_user
-- class: groups of a user
-- role: corebench
-- params: user_many_groups
-- same-as: ref.groups_of_user
SELECT g.id, g.name FROM core_api.group_members_public m
  JOIN core_api.groups_public g ON g.id = m.group_id
 WHERE m.user_id = $1
 ORDER BY lower(g.name), g.id
 LIMIT 200;
