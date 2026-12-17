-- name: users_search.low
-- class: name search prefix (low selectivity)
-- role: corebench
-- params: search_low
-- same-as: ref.users_search.low
-- note: core_api.users_search (PR-07): folded prefix of the name or (one word) of its last word, keyset on (folded name, id), LIMIT 20.
SELECT id, name, status, created_at FROM core_api.users_search($1, NULL, NULL, 20);
