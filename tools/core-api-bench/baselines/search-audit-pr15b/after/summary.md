# core-api-bench results: wk_bench_15b

- Run: 2026-12-18T10:31:32Z to 2026-12-18T10:39:34Z (UTC)
- PostgreSQL: PostgreSQL 16.15 (Debian 16.15-1.pgdg13+2) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
- Client: go1.26.12 linux/amd64, 16 CPUs visible
- Dataset: anchor_day=2026-12-18, audit_months=24, audit_rows=10000000, groups=50000, jobs=50000, memberships=200000, resources=50000, users=500000
- Rows: core.audit_events=10000000, core.group_members=200000, core.groups=50000, core.jobs=50000, core.plugins=14, core.users=500000, inventory.resources=50000
- Size (MB, with indexes): core.audit_events=6206, core.group_members=34, core.groups=24, core.jobs=26, core.plugins=0, core.users=563, inventory.resources=32
- Settings: default_statistics_target=100, effective_cache_size=524288 8kB, effective_io_concurrency=1, enable_partition_pruning=on, huge_pages=try, jit=on, max_connections=100, max_parallel_workers_per_gather=2, plan_cache_mode=auto, random_page_cost=4, seq_page_cost=1, server_version=16.15 (Debian 16.15-1.pgdg13+2), shared_buffers=16384 8kB, work_mem=4096 kB
- Roles: webkit_plugin_corebench=connlimit=42 search_path=corebench, core_api statement_timeout=10000 lock_timeout=5000 idle_in_transaction_session_timeout=30000, webkit_plugin_inventory=connlimit=42 search_path=inventory, core_api statement_timeout=10000 lock_timeout=5000 idle_in_transaction_session_timeout=30000

Latency in ms (client wall time, warm). Cold = first run on a new connection. Plan = the EXPLAIN ANALYZE run (server execution time, shared buffers hit+read). Partitions = audit_events partitions scanned / total.

| query | class | role | cold | p50 | p95 | p99 | n | rows | exec ms | buffers | plan shape | scans | partitions | same result |
|---|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---|---|---|---|
| stats_audit_range.30d | stats_audit_range 30 days (PR-09) | corebench | 287.40 | 251.68 | 277.77 | 306.56 | 81 | 712 | 265.30 | 2928 | Sort |  |  | yes = ref.audit_range.30d |
| users_search.selective | name search prefix | corebench | 31.06 | 4.67 | 6.45 | 8.10 | 200 | 20 | 4.30 | 33 | Function Scan |  |  | yes = ref.users_search.selective |
| ref.users_search.selective | name search prefix | admin | 56.25 | 27.92 | 35.65 | 41.96 | 200 | 20 | 23.01 | 571 | Limit > Sort > BitmapOr | Bitmap Heap Scan users; Bitmap Index Scan (users_fold_trgm_gin); Bitmap Index Scan (users_name_fold_idx) |  |  |
| ref.audit_range.30d | stats_audit_range 30 days (PR-09) | admin | 488.20 | 241.47 | 376.12 | 388.84 | 78 | 712 | 281.14 | 6711 | Sort > HashedAggregate > Gather > HashedAggregate > Append | Index Only Scan audit_events_* (audit_events_2026_11_occurred_at_module_action_result_idx); Seq Scan audit_events_* | 2/29 |  |
| users_search.low | name search prefix (low selectivity) | corebench | 16.88 | 2.63 | 6.06 | 7.95 | 200 | 20 | 2.07 | 34 | Function Scan |  |  | yes = ref.users_search.low |
| ref.users_search.low | name search prefix (low selectivity) | admin | 97.48 | 60.09 | 91.81 | 100.78 | 200 | 20 | 43.91 | 2636 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| stats_audit_range.30d_by_module | stats_audit_range 30 days (PR-09) | corebench | 210.22 | 226.91 | 281.35 | 390.28 | 87 | 217 | 233.47 | 2928 | Sort > HashedAggregate |  |  |  |
| users_search.empty | name search prefix (empty result) | corebench | 30.29 | 4.38 | 6.31 | 8.45 | 200 | 0 | 2.59 | 52 | Function Scan |  |  | yes = ref.users_search.empty |
| ref.users_search.empty | name search prefix (empty result) | admin | 17.22 | 1.92 | 4.38 | 5.43 | 200 | 0 | 0.15 | 12 | Limit > Sort > BitmapOr | Bitmap Heap Scan users; Bitmap Index Scan (users_fold_trgm_gin); Bitmap Index Scan (users_name_fold_idx) |  |  |
| stats_audit_range.366d | stats_audit_range 366 days (PR-09, the maximum range) | corebench | 1982.98 | 1693.13 | 2437.35 | 2508.21 | 30 | 8410 | 1737.78 | 34922 | Sort |  |  | yes = ref.audit_range.366d |
| users_search.unaccented | name search prefix (unaccented input) | corebench | 31.81 | 2.87 | 5.81 | 7.95 | 200 | 20 | 2.10 | 33 | Function Scan |  |  | yes = ref.users_search.unaccented |
| ref.users_search.unaccented | name search prefix (unaccented input) | admin | 141.09 | 81.42 | 179.09 | 185.72 | 200 | 20 | 113.53 | 4792 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| ref.audit_range.366d | stats_audit_range 366 days (PR-09, the maximum range) | admin | 2796.44 | 3066.11 | 3592.79 | 3624.77 | 30 | 8410 | 2900.53 | 111951 | SortedAggregate > Gather Merge > Sort > HashedAggregate > Append | Index Only Scan audit_events_* (audit_events_2025_12_occurred_at_module_action_result_idx); Seq Scan audit_events_* x12 | 13/29 |  |
| users_search.word | name search word prefix | corebench | 25.61 | 6.35 | 10.22 | 12.41 | 200 | 20 | 7.31 | 175 | Function Scan |  |  | yes = ref.users_search.word |
| ref.users_search.word | name search word prefix | admin | 19.79 | 3.24 | 6.56 | 7.42 | 200 | 20 | 1.10 | 52 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| stats_audit_range.7d | stats_audit_range 7 days (PR-09) | corebench | 131.89 | 67.30 | 89.03 | 101.88 | 200 | 169 | 65.42 | 729 | Sort |  |  | yes = ref.audit_range.7d |
| stats_audit_range.90d | stats_audit_range 90 days (PR-09) | corebench | 568.28 | 503.78 | 560.34 | 612.00 | 40 | 2086 | 489.42 | 8659 | Sort |  |  | yes = ref.audit_range.90d |
| ref.audit_range.7d | stats_audit_range 7 days (PR-09) | admin | 186.59 | 152.58 | 194.06 | 227.63 | 129 | 169 | 155.02 | 5466 | Sort > HashedAggregate > Gather > HashedAggregate > Append | Seq Scan audit_events_* | 1/29 |  |
| ref.audit_range.90d | stats_audit_range 90 days (PR-09) | admin | 750.10 | 775.20 | 1013.89 | 1016.40 | 30 | 2086 | 949.91 | 25819 | Sort > HashedAggregate > Gather > HashedAggregate > Append | Index Only Scan audit_events_* (audit_events_2026_09_occurred_at_module_action_result_idx); Seq Scan audit_events_* x3 | 4/29 |  |
| groups_search.prefix | group search prefix | corebench | 39.16 | 2.92 | 7.34 | 12.92 | 200 | 20 | 2.52 | 29 | Function Scan |  |  | yes = ref.groups_search.prefix |
| ref.groups_search.prefix | group search prefix | admin | 80.31 | 18.23 | 30.55 | 39.68 | 200 | 20 | 12.66 | 831 | Limit | Index Only Scan groups (groups_name_fold_idx) |  |  |
| users_search.mid_f40 | name search middle word (rare word in 40 names (the word-suffix index)) | corebench | 29.63 | 2.81 | 5.30 | 7.99 | 200 | 20 | 3.01 | 116 | Function Scan |  |  | yes = ref.users_search.mid_f40 |
| ref.users_search.mid_f40 | name search middle word (rare word in 40 names (the word-suffix index)) | admin | 12.08 | 2.59 | 4.21 | 6.47 | 200 | 20 | 1.59 | 37 | Limit > Sort > BitmapOr | Bitmap Heap Scan users; Bitmap Index Scan (users_fold_trgm_gin); Bitmap Index Scan (users_name_fold_idx) |  |  |
| users_search.mid_f400 | name search middle word (rare word in 400 names) | corebench | 29.62 | 3.98 | 8.85 | 11.96 | 200 | 20 | 4.13 | 124 | Function Scan |  |  | yes = ref.users_search.mid_f400 |
| ref.users_search.mid_f400 | name search middle word (rare word in 400 names) | admin | 44.53 | 17.01 | 27.02 | 34.17 | 200 | 20 | 15.10 | 38 | Limit > Sort > BitmapOr | Bitmap Heap Scan users; Bitmap Index Scan (users_fold_trgm_gin); Bitmap Index Scan (users_name_fold_idx) |  |  |
| users_search.mid_f1500 | name search middle word (word in 1,500 names (0.3%)) | corebench | 31.41 | 6.56 | 8.92 | 10.04 | 200 | 20 | 5.58 | 183 | Function Scan |  |  | yes = ref.users_search.mid_f1500 |
| ref.users_search.mid_f1500 | name search middle word (word in 1,500 names (0.3%)) | admin | 120.35 | 54.62 | 86.17 | 100.56 | 200 | 20 | 88.77 | 64 | Limit > Sort > BitmapOr | Bitmap Heap Scan users; Bitmap Index Scan (users_fold_trgm_gin); Bitmap Index Scan (users_name_fold_idx) |  |  |
| users_search.mid_f4000 | name search middle word (word in 4,000 names (0.8%)) | corebench | 20.56 | 3.64 | 7.51 | 8.89 | 200 | 20 | 3.17 | 131 | Function Scan |  |  | yes = ref.users_search.mid_f4000 |
| ref.users_search.mid_f4000 | name search middle word (word in 4,000 names (0.8%)) | admin | 9.76 | 0.92 | 1.52 | 2.61 | 200 | 20 | 0.05 | 4 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| users_search.mid_common | name search middle word (common middle word (about 17% of the names)) | corebench | 24.90 | 6.20 | 12.52 | 13.77 | 200 | 20 | 4.53 | 178 | Function Scan |  |  | yes = ref.users_search.mid_common |
| ref.users_search.mid_common | name search middle word (common middle word (about 17% of the names)) | admin | 8.73 | 2.98 | 6.46 | 8.66 | 200 | 20 | 1.59 | 57 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| users_search.mid_phrase | name search middle word (two consecutive common words) | corebench | 26.55 | 10.85 | 16.37 | 20.60 | 200 | 20 | 5.68 | 263 | Function Scan |  |  | yes = ref.users_search.mid_phrase |
| ref.users_search.mid_phrase | name search middle word (two consecutive common words) | admin | 14.77 | 4.49 | 8.99 | 11.47 | 200 | 20 | 3.06 | 141 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| users_search.mid_rare_pair | name search middle word (rare word then a common one) | corebench | 21.45 | 3.09 | 5.33 | 6.66 | 200 | 0 | 2.87 | 32 | Function Scan |  |  | yes = ref.users_search.mid_rare_pair |
| ref.users_search.mid_rare_pair | name search middle word (rare word then a common one) | admin | 9.36 | 1.74 | 4.11 | 5.57 | 200 | 0 | 0.75 | 45 | Limit > Sort > BitmapOr | Bitmap Heap Scan users; Bitmap Index Scan (users_fold_trgm_gin); Bitmap Index Scan (users_name_fold_idx) |  |  |
| users_search.mid_one_char | name search middle word (one letter) | corebench | 31.95 | 7.74 | 10.90 | 13.75 | 200 | 20 | 6.47 | 170 | Function Scan |  |  | yes = ref.users_search.mid_one_char |
| ref.users_search.mid_one_char | name search middle word (one letter) | admin | 12.65 | 1.70 | 4.65 | 5.54 | 200 | 20 | 0.07 | 4 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| groups_search.mid_f30 | group search middle word (rare word in 30 groups) | corebench | 37.15 | 2.81 | 4.44 | 5.21 | 200 | 20 | 1.83 | 99 | Function Scan |  |  | yes = ref.groups_search.mid_f30 |
| ref.groups_search.mid_f30 | group search middle word (rare word in 30 groups) | admin | 1159.31 | 139.45 | 204.75 | 289.06 | 138 | 20 | 787.00 | 652 | Limit > Sort | Seq Scan groups |  |  |
| groups_search.mid_f600 | group search middle word (word in 600 groups) | corebench | 21.16 | 4.97 | 9.71 | 15.26 | 200 | 20 | 2.35 | 92 | Function Scan |  |  | yes = ref.groups_search.mid_f600 |
| ref.groups_search.mid_f600 | group search middle word (word in 600 groups) | admin | 6.96 | 0.41 | 0.84 | 2.26 | 200 | 20 | 0.05 | 4 | Limit | Index Only Scan groups (groups_name_fold_idx) |  |  |
| groups_search.mid_common | group search middle word (common word (about 12% of the groups)) | corebench | 22.51 | 4.41 | 9.22 | 13.10 | 200 | 20 | 4.61 | 202 | Function Scan |  |  | yes = ref.groups_search.mid_common |
| ref.groups_search.mid_common | group search middle word (common word (about 12% of the groups)) | admin | 10.00 | 17.63 | 37.73 | 40.66 | 200 | 20 | 1.53 | 113 | Limit | Index Only Scan groups (groups_name_fold_idx) |  |  |
