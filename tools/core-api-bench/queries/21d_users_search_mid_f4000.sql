-- name: users_search.mid_f4000
-- class: name search middle word (word in 4,000 names (0.8%))
-- role: corebench
-- params: word_f4000
-- same-as: ref.users_search.mid_f4000
-- note: core_api.users_search (B1): prefix of the name or of any word, (folded name, id), LIMIT 20.
SELECT id, name, status, created_at FROM core_api.users_search($1, NULL, NULL, 20);
