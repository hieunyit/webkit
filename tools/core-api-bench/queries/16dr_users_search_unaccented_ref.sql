-- name: ref.users_search.unaccented
-- class: name search prefix (unaccented input)
-- role: admin
-- params: search_unaccented
SELECT id, name, status, created_at FROM core.users
 WHERE core.name_fold(name) LIKE core.name_fold($1) || '%'
    OR (position(' ' IN core.name_fold($1)) = 0 AND core.name_fold_last(name) LIKE core.name_fold($1) || '%')
 ORDER BY core.name_fold(name) COLLATE "C", id
 LIMIT 20;
