-- name: ref.groups_page.first_page
-- class: group pagination
-- role: admin
SELECT id, name, source FROM core.groups
 ORDER BY core.name_fold(name) COLLATE "C", id
 LIMIT 100;
