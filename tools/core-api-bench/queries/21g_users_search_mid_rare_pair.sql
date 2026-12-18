-- name: users_search.mid_rare_pair
-- class: name search middle word (rare word then a common one)
-- role: corebench
-- params: words_rare_pair
-- same-as: ref.users_search.mid_rare_pair
-- note: core_api.users_search (B1): prefix of the name or of any word, (folded name, id), LIMIT 20.
SELECT id, name, status, created_at FROM core_api.users_search($1, NULL, NULL, 20);
