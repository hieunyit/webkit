-- name: group_members_page.huge_group
-- class: group members page
-- role: corebench
-- params: group_huge, members_cursor
-- concurrency: yes
-- same-as: ref.group_members.huge_group_page
-- note: core_api.group_members_page (PR-08): keyset page of 200 in the middle of the biggest group.
SELECT group_id, user_id FROM core_api.group_members_page($1, $2, 200);
