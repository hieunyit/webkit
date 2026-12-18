-- name: ref.users_search.mid_f4000
-- class: name search middle word (word in 4,000 names (0.8%))
-- role: admin
-- params: word_f4000
SELECT id, name, status, created_at FROM core.users
 WHERE core.name_fold(name) LIKE core.name_fold($1) || '%'
    OR core.name_fold(name) LIKE '% ' || core.name_fold($1) || '%'
 ORDER BY core.name_fold(name) COLLATE "C", id
 LIMIT 20;
