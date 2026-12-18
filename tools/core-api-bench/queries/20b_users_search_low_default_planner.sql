-- name: users_search.low.default_planner
-- class: name search prefix low selectivity (default planner)
-- role: corebench
-- concurrency: yes
-- params: search_low
-- same-as: ref.users_search.low
-- note: bench copy of core_api.users_search WITHOUT enable_seqscan/enable_bitmapscan off (fixtures/planner_variants.sql); compare with users_search.low
SELECT id, name, status, created_at FROM core_api.bench_users_search_default_planner($1, NULL, NULL, 20);
