-- name: groups_search.mid_f600
-- class: group search middle word (word in 600 groups)
-- role: corebench
-- params: group_word_f600
-- same-as: ref.groups_search.mid_f600
-- note: core_api.groups_search (B1): prefix of the name or of any word, (folded name, id), LIMIT 20.
SELECT id, name, source FROM core_api.groups_search($1, NULL, NULL, 20);
