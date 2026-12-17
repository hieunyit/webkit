-- name: ref.groups.search_prefix
-- class: group search prefix
-- role: admin
-- params: group_search
SELECT id, name, source FROM core.groups
 WHERE name ILIKE $1 || '%'
 ORDER BY lower(name), id
 LIMIT 20;
