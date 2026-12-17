-- name: ref.users_search.low
-- class: name search prefix (low selectivity)
-- role: admin
-- params: search_low
SELECT id, name, status, created_at FROM core.users
 WHERE core.name_fold(name) LIKE core.name_fold($1) || '%'
    OR (position(' ' IN core.name_fold($1)) = 0 AND core.name_fold_last(name) LIKE core.name_fold($1) || '%')
 ORDER BY core.name_fold(name) COLLATE "C", id
 LIMIT 20;
