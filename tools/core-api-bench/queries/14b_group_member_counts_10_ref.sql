-- name: ref.group_member_counts.10_groups
-- class: group member counts (10 biggest groups)
-- role: admin
-- params: groups_10
SELECT group_id, count(*)::bigint AS n FROM core.group_members
 WHERE group_id = ANY($1) AND (expires_at IS NULL OR expires_at > now())
 GROUP BY group_id ORDER BY group_id;
