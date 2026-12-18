-- name: users_search.word.default_planner
-- class: name search last word (default planner)
-- role: corebench
-- concurrency: yes
-- params: search_contains
-- same-as: ref.users_search.word
-- note: bench copy of core_api.users_search WITHOUT enable_seqscan/enable_bitmapscan off (fixtures/planner_variants.sql); compare with users_search.word
SELECT id, name, status, created_at FROM core_api.bench_users_search_default_planner($1, NULL, NULL, 20);
