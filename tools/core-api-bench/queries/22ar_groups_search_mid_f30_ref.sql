-- name: ref.groups_search.mid_f30
-- class: group search middle word (rare word in 30 groups)
-- role: admin
-- params: group_word_f30
SELECT id, name, source FROM core.groups
 WHERE core.name_fold(name) LIKE core.name_fold($1) || '%' OR core.name_fold(name) LIKE '% ' || core.name_fold($1) || '%'
 ORDER BY core.name_fold(name) COLLATE "C", id
 LIMIT 20;
