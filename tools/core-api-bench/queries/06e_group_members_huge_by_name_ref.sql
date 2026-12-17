-- name: ref.group_members.huge_group_by_name
-- class: group members page (sorted by member name)
-- role: admin
-- params: group_huge
SELECT u.id, u.name, u.status FROM core.group_members m
  JOIN core.users u ON u.id = m.user_id
 WHERE m.group_id = $1 AND (m.expires_at IS NULL OR m.expires_at > now())
 ORDER BY lower(u.name), u.id
 LIMIT 50;
