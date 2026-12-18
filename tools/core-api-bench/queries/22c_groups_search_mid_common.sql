-- name: groups_search.mid_common
-- class: group search middle word (common word (about 12% of the groups))
-- role: corebench
-- params: group_word_common
-- same-as: ref.groups_search.mid_common
-- note: core_api.groups_search (B1): prefix of the name or of any word, (folded name, id), LIMIT 20.
SELECT id, name, source FROM core_api.groups_search($1, NULL, NULL, 20);
