-- name: ref.user_groups_page.many_groups
-- class: groups of a user
-- role: admin
-- params: user_many_groups
SELECT group_id, user_id FROM core.group_members
 WHERE user_id = $1 AND (expires_at IS NULL OR expires_at > now())
 ORDER BY group_id
 LIMIT 200;
