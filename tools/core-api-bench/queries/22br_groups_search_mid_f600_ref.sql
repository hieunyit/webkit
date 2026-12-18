-- name: ref.groups_search.mid_f600
-- class: group search middle word (word in 600 groups)
-- role: admin
-- params: group_word_f600
SELECT id, name, source FROM core.groups
 WHERE core.name_fold(name) LIKE core.name_fold($1) || '%' OR core.name_fold(name) LIKE '% ' || core.name_fold($1) || '%'
 ORDER BY core.name_fold(name) COLLATE "C", id
 LIMIT 20;
