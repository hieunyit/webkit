-- name: users_search.mid_phrase
-- class: name search middle word (two consecutive common words)
-- role: corebench
-- params: words_common
-- same-as: ref.users_search.mid_phrase
-- note: core_api.users_search (B1): prefix of the name or of any word, (folded name, id), LIMIT 20.
SELECT id, name, status, created_at FROM core_api.users_search($1, NULL, NULL, 20);
