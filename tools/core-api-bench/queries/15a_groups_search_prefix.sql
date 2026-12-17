-- name: groups_public.search_prefix
-- class: group search prefix
-- role: corebench
-- params: group_search
-- same-as: ref.groups.search_prefix
SELECT id, name, source FROM core_api.groups_public
 WHERE name ILIKE $1 || '%'
 ORDER BY lower(name), id
 LIMIT 20;
