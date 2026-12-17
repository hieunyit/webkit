-- name: groups_search.prefix
-- class: group search prefix
-- role: corebench
-- params: group_search
-- same-as: ref.groups_search.prefix
-- note: core_api.groups_search (PR-08): folded word-prefix match, keyset on (folded name, id), LIMIT 20.
SELECT id, name, source FROM core_api.groups_search($1, NULL, NULL, 20);
