-- name: users_search.mid_one_char
-- class: name search middle word (one letter)
-- role: corebench
-- params: word_one_char
-- same-as: ref.users_search.mid_one_char
-- note: core_api.users_search (B1): prefix of the name or of any word, (folded name, id), LIMIT 20.
SELECT id, name, status, created_at FROM core_api.users_search($1, NULL, NULL, 20);
