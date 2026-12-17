-- name: ref.group_has_member.huge_group
-- class: membership check
-- role: admin
-- params: group_huge, members_cursor
SELECT EXISTS (SELECT 1 FROM core.group_members
                WHERE group_id = $1 AND user_id = $2 AND (expires_at IS NULL OR expires_at > now())) AS member;
