-- name: ref.users_search.mid_common
-- class: name search middle word (common middle word (about 17% of the names))
-- role: admin
-- params: word_common
SELECT id, name, status, created_at FROM core.users
 WHERE core.name_fold(name) LIKE core.name_fold($1) || '%'
    OR core.name_fold(name) LIKE '% ' || core.name_fold($1) || '%'
 ORDER BY core.name_fold(name) COLLATE "C", id
 LIMIT 20;
