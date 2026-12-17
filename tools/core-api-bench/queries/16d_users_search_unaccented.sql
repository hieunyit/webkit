-- name: users_search.unaccented
-- class: name search prefix (unaccented input)
-- role: corebench
-- params: search_unaccented
-- same-as: ref.users_search.unaccented
-- note: core_api.users_search (PR-07): folded prefix of the name or (one word) of its last word, keyset on (folded name, id), LIMIT 20.
SELECT id, name, status, created_at FROM core_api.users_search($1, NULL, NULL, 20);
