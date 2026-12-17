-- name: group_member_counts.10_groups
-- class: group member counts (10 biggest groups)
-- role: corebench
-- params: groups_10
-- same-as: ref.group_member_counts.10_groups
SELECT group_id, n FROM core_api.group_member_counts WHERE group_id = ANY($1) ORDER BY group_id;
