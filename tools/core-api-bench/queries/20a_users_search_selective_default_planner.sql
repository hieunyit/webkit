-- name: users_search.selective.default_planner
-- class: name search prefix (default planner)
-- role: corebench
-- concurrency: yes
-- params: search_selective
-- same-as: ref.users_search.selective
-- note: bench copy of core_api.users_search WITHOUT enable_seqscan/enable_bitmapscan off (fixtures/planner_variants.sql); compare with users_search.selective
SELECT id, name, status, created_at FROM core_api.bench_users_search_default_planner($1, NULL, NULL, 20);
