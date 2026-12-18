-- name: users_search.mid_common
-- class: name search middle word (common middle word (about 17% of the names))
-- role: corebench
-- params: word_common
-- same-as: ref.users_search.mid_common
-- note: core_api.users_search (B1): prefix of the name or of any word, (folded name, id), LIMIT 20.
SELECT id, name, status, created_at FROM core_api.users_search($1, NULL, NULL, 20);
