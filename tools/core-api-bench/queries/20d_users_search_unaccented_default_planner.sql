-- name: users_search.unaccented.default_planner
-- class: name search unaccented (default planner)
-- role: corebench
-- params: search_unaccented
-- same-as: ref.users_search.unaccented
-- note: bench copy of core_api.users_search WITHOUT enable_seqscan/enable_bitmapscan off (fixtures/planner_variants.sql); compare with users_search.unaccented
SELECT id, name, status, created_at FROM core_api.bench_users_search_default_planner($1, NULL, NULL, 20);
