-- name: ref.users_search.mid_f1500
-- class: name search middle word (word in 1,500 names (0.3%))
-- role: admin
-- params: word_f1500
SELECT id, name, status, created_at FROM core.users
 WHERE core.name_fold(name) LIKE core.name_fold($1) || '%'
    OR core.name_fold(name) LIKE '% ' || core.name_fold($1) || '%'
 ORDER BY core.name_fold(name) COLLATE "C", id
 LIMIT 20;
