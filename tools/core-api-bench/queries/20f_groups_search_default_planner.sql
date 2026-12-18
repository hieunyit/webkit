-- name: groups_search.prefix.default_planner
-- class: group search prefix (default planner)
-- role: corebench
-- concurrency: yes
-- params: group_search
-- same-as: ref.groups_search.prefix
-- note: bench copy of core_api.groups_search WITHOUT the planner settings; compare with groups_search.prefix
SELECT id, name, source FROM core_api.bench_groups_search_default_planner($1, NULL, NULL, 20);
