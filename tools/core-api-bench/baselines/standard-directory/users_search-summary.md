# core-api-bench results: wk_bench_dir_search (second run, users_search only)

- Run: 2026-12-17T22:38:58Z to 2026-12-17T22:39:34Z (UTC)
- PostgreSQL: PostgreSQL 16.15 (Debian 16.15-1.pgdg13+2) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
- Client: go1.26.12 linux/amd64, 16 CPUs visible
- Dataset: anchor_day=2026-12-17, audit_months=12, audit_rows=1000000, groups=5000, jobs=50000, memberships=200000, resources=500000, users=50000
- Rows: core.audit_events=1000000, core.group_members=200000, core.groups=5000, core.jobs=50000, core.plugins=14, core.users=50000, inventory.resources=500000
- Size (MB, with indexes): core.audit_events=549, core.group_members=32, core.groups=3, core.jobs=26, core.plugins=0, core.users=51, inventory.resources=266
- Settings: default_statistics_target=100, effective_cache_size=524288 8kB, effective_io_concurrency=1, enable_partition_pruning=on, huge_pages=try, jit=on, max_connections=100, max_parallel_workers_per_gather=2, plan_cache_mode=auto, random_page_cost=4, seq_page_cost=1, server_version=16.15 (Debian 16.15-1.pgdg13+2), shared_buffers=16384 8kB, work_mem=4096 kB
- Roles: webkit_plugin_corebench=connlimit=42 search_path=corebench, core_api statement_timeout=10000 lock_timeout=5000 idle_in_transaction_session_timeout=30000, webkit_plugin_inventory=connlimit=42 search_path=inventory, core_api statement_timeout=10000 lock_timeout=5000 idle_in_transaction_session_timeout=30000

Latency in ms (client wall time, warm). Cold = first run on a new connection. Plan = the EXPLAIN ANALYZE run (server execution time, shared buffers hit+read). Partitions = audit_events partitions scanned / total.

| query | class | role | cold | p50 | p95 | p99 | n | rows | exec ms | buffers | plan shape | scans | partitions | same result |
|---|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---|---|---|---|
| users_search.selective | name search prefix | corebench | 23.35 | 3.13 | 4.19 | 5.73 | 200 | 20 | 2.50 | 22 | Function Scan |  |  | yes = ref.users_search.selective |
| ref.users_search.selective | name search prefix | admin | 14.70 | 1.61 | 2.41 | 3.17 | 200 | 20 | 0.09 | 4 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| users_search.low | name search prefix (low selectivity) | corebench | 23.84 | 3.84 | 5.50 | 6.04 | 200 | 20 | 3.05 | 28 | Function Scan |  |  | yes = ref.users_search.low |
| ref.users_search.low | name search prefix (low selectivity) | admin | 70.06 | 41.37 | 54.00 | 65.26 | 200 | 20 | 46.63 | 247 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| users_search.empty | name search prefix (empty result) | corebench | 29.86 | 3.53 | 5.03 | 5.37 | 200 | 0 | 1.61 | 42 | Function Scan |  |  | yes = ref.users_search.empty |
| ref.users_search.empty | name search prefix (empty result) | admin | 15.66 | 1.80 | 2.46 | 2.65 | 200 | 0 | 0.18 | 6 | Limit > Sort > BitmapOr | Bitmap Heap Scan users; Bitmap Index Scan (users_name_fold_idx); Bitmap Index Scan (users_name_last_idx) |  |  |
| users_search.unaccented | name search prefix (unaccented input) | corebench | 24.92 | 2.95 | 4.23 | 5.55 | 200 | 20 | 2.47 | 22 | Function Scan |  |  | yes = ref.users_search.unaccented |
| ref.users_search.unaccented | name search prefix (unaccented input) | admin | 14.55 | 1.70 | 2.39 | 3.17 | 200 | 20 | 0.09 | 4 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| users_search.word | name search last-word prefix | corebench | 30.32 | 6.78 | 8.97 | 13.26 | 200 | 20 | 5.92 | 41 | Function Scan |  |  | yes = ref.users_search.word |
| ref.users_search.word | name search last-word prefix | admin | 19.29 | 4.88 | 6.98 | 9.51 | 200 | 20 | 3.06 | 18 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |

## Concurrency (one plugin pool of the quota size, latency includes waiting for a connection)

| query | role | pool | workers | seconds | ops | qps | p50 | p95 | p99 | errors |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| users_search.selective | corebench | 4 | 4 | 10.0 | 12493 | 1249.1 | 3.03 | 4.52 | 5.96 | 0 |
| users_search.selective | corebench | 4 | 8 | 10.0 | 12123 | 1211.4 | 6.35 | 9.16 | 11.95 | 0 |
