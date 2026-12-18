-- name: ref.users_search.mid_f400
-- class: name search middle word (rare word in 400 names)
-- role: admin
-- params: word_f400
SELECT id, name, status, created_at FROM core.users
 WHERE core.name_fold(name) LIKE core.name_fold($1) || '%'
    OR core.name_fold(name) LIKE '% ' || core.name_fold($1) || '%'
 ORDER BY core.name_fold(name) COLLATE "C", id
 LIMIT 20;
