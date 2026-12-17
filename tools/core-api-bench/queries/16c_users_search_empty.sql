-- name: users_search.empty
-- class: name search prefix (empty result)
-- role: corebench
-- params: search_empty
-- same-as: ref.users_search.empty
-- note: core_api.users_search (PR-07): folded prefix of the name or (one word) of its last word, keyset on (folded name, id), LIMIT 20.
SELECT id, name, status, created_at FROM core_api.users_search($1, NULL, NULL, 20);
