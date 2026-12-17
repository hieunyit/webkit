-- name: group_members_page.huge_group_with_names
-- class: group members page (with names, two-step)
-- role: corebench
-- params: group_huge, members_cursor
-- note: the recommended pattern for a member list with names: one page of ids, then one = ANY on users_directory.
SELECT group_id, user_id FROM core_api.group_members_page($1, $2, 200);
-- @step
-- params: @prev.user_id
-- enrich: user_id=id
SELECT id, name, status FROM core_api.users_directory WHERE id = ANY($1);
