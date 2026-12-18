-- name: ref.users_search.mid_rare_pair
-- class: name search middle word (rare word then a common one)
-- role: admin
-- params: words_rare_pair
SELECT id, name, status, created_at FROM core.users
 WHERE core.name_fold(name) LIKE core.name_fold($1) || '%'
    OR core.name_fold(name) LIKE '% ' || core.name_fold($1) || '%'
 ORDER BY core.name_fold(name) COLLATE "C", id
 LIMIT 20;
