-- name: users_search.empty.default_planner
-- class: name search prefix empty (default planner)
-- role: corebench
-- concurrency: yes
-- params: search_empty
-- same-as: ref.users_search.empty
-- note: bench copy of core_api.users_search WITHOUT enable_seqscan/enable_bitmapscan off (fixtures/planner_variants.sql); compare with users_search.empty
SELECT id, name, status, created_at FROM core_api.bench_users_search_default_planner($1, NULL, NULL, 20);
