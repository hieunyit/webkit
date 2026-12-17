-- name: ref.groups_of_user
-- class: groups of a user
-- role: admin
-- params: user_many_groups
SELECT g.id, g.name FROM core.group_members m
  JOIN core.groups g ON g.id = m.group_id
 WHERE m.user_id = $1 AND (m.expires_at IS NULL OR m.expires_at > now())
 ORDER BY lower(g.name), g.id
 LIMIT 200;
