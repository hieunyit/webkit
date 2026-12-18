-- name: users_search.mid_f400
-- class: name search middle word (rare word in 400 names)
-- role: corebench
-- params: word_f400
-- same-as: ref.users_search.mid_f400
-- note: core_api.users_search (B1): prefix of the name or of any word, (folded name, id), LIMIT 20.
SELECT id, name, status, created_at FROM core_api.users_search($1, NULL, NULL, 20);
