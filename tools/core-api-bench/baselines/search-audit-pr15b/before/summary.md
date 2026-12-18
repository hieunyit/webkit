# core-api-bench results: wk_bench_15b

- Run: 2026-12-18T09:35:11Z to 2026-12-18T09:47:58Z (UTC)
- PostgreSQL: PostgreSQL 16.15 (Debian 16.15-1.pgdg13+2) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
- Client: go1.26.12 linux/amd64, 16 CPUs visible
- Dataset: anchor_day=2026-12-18, audit_months=24, audit_rows=10000000, groups=50000, jobs=50000, memberships=200000, resources=50000, users=500000
- Rows: core.audit_events=10000000, core.group_members=200000, core.groups=50000, core.jobs=50000, core.plugins=14, core.users=500000, inventory.resources=50000
- Size (MB, with indexes): core.audit_events=5401, core.group_members=34, core.groups=24, core.jobs=26, core.plugins=0, core.users=524, inventory.resources=32
- Settings: default_statistics_target=100, effective_cache_size=524288 8kB, effective_io_concurrency=1, enable_partition_pruning=on, huge_pages=try, jit=on, max_connections=100, max_parallel_workers_per_gather=2, plan_cache_mode=auto, random_page_cost=4, seq_page_cost=1, server_version=16.15 (Debian 16.15-1.pgdg13+2), shared_buffers=16384 8kB, work_mem=4096 kB
- Roles: webkit_plugin_corebench=connlimit=42 search_path=corebench, core_api statement_timeout=10000 lock_timeout=5000 idle_in_transaction_session_timeout=30000, webkit_plugin_inventory=connlimit=42 search_path=inventory, core_api statement_timeout=10000 lock_timeout=5000 idle_in_transaction_session_timeout=30000

Latency in ms (client wall time, warm). Cold = first run on a new connection. Plan = the EXPLAIN ANALYZE run (server execution time, shared buffers hit+read). Partitions = audit_events partitions scanned / total.

| query | class | role | cold | p50 | p95 | p99 | n | rows | exec ms | buffers | plan shape | scans | partitions | same result |
|---|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---|---|---|---|
| ref.groups_of_user | groups of a user | admin | 14.52 | 0.79 | 1.14 | 1.60 | 200 | 3 | 0.21 | 15 | Limit > Sort > Nested Loop | Index Scan group_members (group_members_user_idx); Index Scan groups (groups_pkey) |  |  |
| stats_audit_daily.30d_by_module | stats_audit_daily 30 days | corebench | 8286.68 | 6191.25 | 7670.56 | 7996.37 | 30 | 217 | 6108.07 | 229881 | SortedAggregate > Sort > HashedAggregate > Append | Seq Scan audit_events_* x29 | 29/29 | yes = ref.audit.30d_by_module |
| ref.audit.30d_by_module | stats_audit_daily 30 days | admin | 409.22 | 305.30 | 365.13 | 392.06 | 65 | 217 | 399.73 | 14940 | SortedAggregate > Gather Merge > Sort > HashedAggregate > Append | Seq Scan audit_events_* x6 | 6/29 |  |
| ref.groups.search_prefix | group search prefix | admin | 171.18 | 58.27 | 112.12 | 130.34 | 200 | 20 | 59.60 | 28055 | Limit > Incremental Sort | Index Scan groups (groups_name_lower_uidx) |  |  |
| stats_audit_range.30d | stats_audit_range 30 days (PR-09) | corebench | 339.43 | 336.29 | 389.51 | 405.86 | 60 | 712 | 295.30 | 14942 | Sort |  |  | yes = ref.audit_range.30d |
| users_search.selective | name search prefix | corebench | 26.80 | 2.90 | 4.23 | 4.39 | 200 | 20 | 2.37 | 22 | Function Scan |  |  | yes = ref.users_search.selective |
| ref.users_search.selective | name search prefix | admin | 13.42 | 1.62 | 2.30 | 2.48 | 200 | 20 | 0.07 | 4 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| ref.audit_range.30d | stats_audit_range 30 days (PR-09) | admin | 609.98 | 390.28 | 502.94 | 519.77 | 50 | 712 | 466.46 | 14908 | Sort > HashedAggregate > Gather > HashedAggregate > Append | Seq Scan audit_events_* x2 | 2/29 |  |
| users_search.low | name search prefix (low selectivity) | corebench | 29.26 | 3.50 | 4.23 | 5.03 | 200 | 20 | 3.20 | 28 | Function Scan |  |  | yes = ref.users_search.low |
| ref.users_search.low | name search prefix (low selectivity) | admin | 527.40 | 232.16 | 458.11 | 483.48 | 78 | 20 | 239.81 | 2478 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| stats_audit_range.30d_by_module | stats_audit_range 30 days (PR-09) | corebench | 283.43 | 322.35 | 374.30 | 397.17 | 63 | 217 | 356.38 | 14942 | Sort > HashedAggregate |  |  |  |
| users_search.empty | name search prefix (empty result) | corebench | 37.95 | 3.11 | 3.98 | 4.84 | 200 | 0 | 2.76 | 26 | Function Scan |  |  | yes = ref.users_search.empty |
| ref.users_search.empty | name search prefix (empty result) | admin | 13.38 | 1.76 | 2.29 | 2.50 | 200 | 0 | 0.09 | 6 | Limit > Sort > BitmapOr | Bitmap Heap Scan users; Bitmap Index Scan (users_name_fold_idx); Bitmap Index Scan (users_name_last_idx) |  |  |
| stats_audit_range.366d | stats_audit_range 366 days (PR-09, the maximum range) | corebench | 2810.63 | 2138.37 | 2530.64 | 2580.62 | 30 | 8410 | 2105.60 | 120467 | Sort |  |  | yes = ref.audit_range.366d |
| users_search.unaccented | name search prefix (unaccented input) | corebench | 15.93 | 2.85 | 3.33 | 4.43 | 200 | 20 | 2.09 | 22 | Function Scan |  |  | yes = ref.users_search.unaccented |
| ref.users_search.unaccented | name search prefix (unaccented input) | admin | 12.76 | 1.56 | 1.97 | 2.55 | 200 | 20 | 0.13 | 4 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| ref.audit_range.366d | stats_audit_range 366 days (PR-09, the maximum range) | admin | 3394.09 | 2896.54 | 3461.91 | 3890.78 | 30 | 8410 | 3517.40 | 120366 | SortedAggregate > Gather Merge > Sort > HashedAggregate > Append | Seq Scan audit_events_* x13 | 13/29 |  |
| users_search.word | name search last-word prefix | corebench | 39.37 | 10.24 | 15.21 | 18.07 | 200 | 20 | 11.94 | 73 | Function Scan |  |  | yes = ref.users_search.word |
| ref.users_search.word | name search last-word prefix | admin | 20.89 | 12.14 | 16.84 | 21.86 | 200 | 20 | 10.65 | 50 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| stats_audit_range.7d | stats_audit_range 7 days (PR-09) | corebench | 157.00 | 107.12 | 209.07 | 227.83 | 166 | 169 | 206.08 | 5491 | Sort |  |  | yes = ref.audit_range.7d |
| stats_audit_range.90d | stats_audit_range 90 days (PR-09) | corebench | 836.34 | 675.72 | 813.02 | 839.15 | 30 | 2086 | 672.29 | 34164 | Sort |  |  | yes = ref.audit_range.90d |
| ref.audit_range.7d | stats_audit_range 7 days (PR-09) | admin | 250.77 | 203.84 | 231.45 | 272.03 | 99 | 169 | 217.27 | 5466 | Sort > HashedAggregate > Gather > HashedAggregate > Append | Seq Scan audit_events_* | 1/29 |  |
| ref.audit_range.90d | stats_audit_range 90 days (PR-09) | admin | 1035.28 | 983.73 | 1203.06 | 1260.21 | 30 | 2086 | 1228.14 | 34112 | Sort > HashedAggregate > Gather > HashedAggregate > Append | Seq Scan audit_events_* x4 | 4/29 |  |
| groups_search.prefix | group search prefix | corebench | 130.96 | 18.43 | 25.97 | 42.88 | 200 | 20 | 13.05 | 763 | Function Scan |  |  | yes = ref.groups_search.prefix |
| ref.groups_search.prefix | group search prefix | admin | 35.43 | 23.14 | 26.46 | 38.26 | 200 | 20 | 23.93 | 747 | Limit | Index Only Scan groups (groups_name_fold_idx) |  |  |
| ref.groups_page.first_page | group pagination | admin | 6.38 | 0.81 | 1.11 | 1.32 | 200 | 100 | 0.11 | 5 | Limit | Index Only Scan groups (groups_name_fold_idx) |  |  |
| users_search.selective.default_planner | name search prefix (default planner) | corebench | 2.85 | 0.00 | 0.00 | 0.00 | 0 | 0 | 0.00 | 0 |  |  |  | ERROR: step 1: ERROR: permission denied for function bench_users_search_default_planner (SQLSTATE 42501) |
| users_search.low.default_planner | name search prefix low selectivity (default planner) | corebench | 2.60 | 0.00 | 0.00 | 0.00 | 0 | 0 | 0.00 | 0 |  |  |  | ERROR: step 1: ERROR: permission denied for function bench_users_search_default_planner (SQLSTATE 42501) |
| users_search.empty.default_planner | name search prefix empty (default planner) | corebench | 2.62 | 0.00 | 0.00 | 0.00 | 0 | 0 | 0.00 | 0 |  |  |  | ERROR: step 1: ERROR: permission denied for function bench_users_search_default_planner (SQLSTATE 42501) |
| users_search.unaccented.default_planner | name search unaccented (default planner) | corebench | 3.03 | 0.00 | 0.00 | 0.00 | 0 | 0 | 0.00 | 0 |  |  |  | ERROR: step 1: ERROR: permission denied for function bench_users_search_default_planner (SQLSTATE 42501) |
| users_search.word.default_planner | name search last word (default planner) | corebench | 1.99 | 0.00 | 0.00 | 0.00 | 0 | 0 | 0.00 | 0 |  |  |  | ERROR: step 1: ERROR: permission denied for function bench_users_search_default_planner (SQLSTATE 42501) |
| groups_search.prefix.default_planner | group search prefix (default planner) | corebench | 3.40 | 0.00 | 0.00 | 0.00 | 0 | 0 | 0.00 | 0 |  |  |  | ERROR: step 1: ERROR: permission denied for function bench_groups_search_default_planner (SQLSTATE 42501) |
