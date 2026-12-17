-- name: groups_page.first_page
-- class: group pagination
-- role: corebench
-- same-as: ref.groups_page.first_page
SELECT id, name, source FROM core_api.groups_page(NULL, NULL, 100);
