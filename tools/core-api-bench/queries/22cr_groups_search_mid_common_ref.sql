-- name: ref.groups_search.mid_common
-- class: group search middle word (common word (about 12% of the groups))
-- role: admin
-- params: group_word_common
SELECT id, name, source FROM core.groups
 WHERE core.name_fold(name) LIKE core.name_fold($1) || '%' OR core.name_fold(name) LIKE '% ' || core.name_fold($1) || '%'
 ORDER BY core.name_fold(name) COLLATE "C", id
 LIMIT 20;
