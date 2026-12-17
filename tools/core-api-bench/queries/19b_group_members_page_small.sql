-- name: group_members_page.small_group
-- class: group members page
-- role: corebench
-- params: group_small
-- same-as: ref.group_members.small_group_page
SELECT group_id, user_id FROM core_api.group_members_page($1, NULL, 200);
