-- name: group_has_member.huge_group
-- class: membership check
-- role: corebench
-- params: group_huge, members_cursor
-- same-as: ref.group_has_member.huge_group
SELECT core_api.group_has_member($1, $2) AS member;
