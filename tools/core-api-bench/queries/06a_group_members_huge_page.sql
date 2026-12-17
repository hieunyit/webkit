-- name: group_members_public.huge_group_page
-- class: group members page
-- role: corebench
-- params: group_huge, members_cursor
-- same-as: ref.group_members.huge_group_page
-- note: keyset page of 200 in the middle of the biggest group (10% of all memberships).
SELECT group_id, user_id FROM core_api.group_members_public
 WHERE group_id = $1 AND user_id > $2
 ORDER BY user_id
 LIMIT 200;
