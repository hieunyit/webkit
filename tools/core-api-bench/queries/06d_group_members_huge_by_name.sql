-- name: group_members_public.huge_group_by_name
-- class: group members page (sorted by member name)
-- role: corebench
-- params: group_huge
-- same-as: ref.group_members.huge_group_by_name
-- note: first page of the biggest group ordered by member name: needs every member joined before LIMIT.
SELECT u.id, u.name, u.status FROM core_api.group_members_public m
  JOIN core_api.users_public u ON u.id = m.user_id
 WHERE m.group_id = $1
 ORDER BY lower(u.name), u.id
 LIMIT 50;
