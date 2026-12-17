-- name: ref.group_members.huge_group_page
-- class: group members page
-- role: admin
-- params: group_huge, members_cursor
SELECT group_id, user_id FROM core.group_members
 WHERE group_id = $1 AND user_id > $2 AND (expires_at IS NULL OR expires_at > now())
 ORDER BY user_id
 LIMIT 200;
