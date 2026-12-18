-- name: users_search.mid_f1500
-- class: name search middle word (word in 1,500 names (0.3%))
-- role: corebench
-- params: word_f1500
-- same-as: ref.users_search.mid_f1500
-- note: core_api.users_search (B1): prefix of the name or of any word, (folded name, id), LIMIT 20.
SELECT id, name, status, created_at FROM core_api.users_search($1, NULL, NULL, 20);
