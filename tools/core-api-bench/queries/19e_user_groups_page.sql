-- name: user_groups_page.many_groups
-- class: groups of a user
-- role: corebench
-- params: user_many_groups
-- same-as: ref.user_groups_page.many_groups
SELECT group_id, user_id FROM core_api.user_groups_page($1, NULL, 200);
