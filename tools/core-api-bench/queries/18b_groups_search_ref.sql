-- name: ref.groups_search.prefix
-- class: group search prefix
-- role: admin
-- params: group_search
SELECT id, name, source FROM core.groups
 WHERE (core.name_fold(name) LIKE core.name_fold($1) || '%' OR core.name_fold(name) LIKE '% ' || core.name_fold($1) || '%')
 ORDER BY core.name_fold(name) COLLATE "C", id
 LIMIT 20;
