-- name: groups_search.mid_f30
-- class: group search middle word (rare word in 30 groups)
-- role: corebench
-- params: group_word_f30
-- same-as: ref.groups_search.mid_f30
-- note: core_api.groups_search (B1): prefix of the name or of any word, (folded name, id), LIMIT 20.
SELECT id, name, source FROM core_api.groups_search($1, NULL, NULL, 20);
