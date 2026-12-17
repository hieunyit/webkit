-- name: group_members_public.small_group_page
-- class: group members page
-- role: corebench
-- params: group_small
SELECT group_id, user_id FROM core_api.group_members_public
 WHERE group_id = $1
 ORDER BY user_id
 LIMIT 200;
