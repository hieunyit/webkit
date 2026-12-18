-- name: ref.users_search.word
-- class: name search word prefix
-- role: admin
-- params: search_contains
SELECT id, name, status, created_at FROM core.users
 WHERE core.name_fold(name) LIKE core.name_fold($1) || '%'
    OR core.name_fold(name) LIKE '% ' || core.name_fold($1) || '%'
 ORDER BY core.name_fold(name) COLLATE "C", id
 LIMIT 20;
