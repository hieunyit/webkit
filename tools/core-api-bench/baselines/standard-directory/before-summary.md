# core-api-bench results: wk_bench_dir_before

- Run: 2026-12-17T18:49:28Z to 2026-12-17T18:53:32Z (UTC)
- PostgreSQL: PostgreSQL 16.15 (Debian 16.15-1.pgdg13+2) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
- Client: go1.26.12 linux/amd64, 16 CPUs visible
- Dataset: anchor_day=2026-12-17, audit_months=12, audit_rows=1000000, groups=5000, jobs=50000, memberships=200000, resources=500000, users=50000
- Rows: core.audit_events=1000000, core.group_members=200000, core.groups=5000, core.jobs=50000, core.plugins=14, core.users=50000, inventory.resources=500000
- Size (MB, with indexes): core.audit_events=549, core.group_members=32, core.groups=3, core.jobs=26, core.plugins=0, core.users=39, inventory.resources=266
- Settings: default_statistics_target=100, effective_cache_size=524288 8kB, effective_io_concurrency=1, enable_partition_pruning=on, huge_pages=try, jit=on, max_connections=100, max_parallel_workers_per_gather=2, plan_cache_mode=auto, random_page_cost=4, seq_page_cost=1, server_version=16.15 (Debian 16.15-1.pgdg13+2), shared_buffers=16384 8kB, work_mem=4096 kB
- Roles: webkit_plugin_corebench=connlimit=42 search_path=corebench, core_api statement_timeout=10000 lock_timeout=5000 idle_in_transaction_session_timeout=30000, webkit_plugin_inventory=connlimit=42 search_path=inventory, core_api statement_timeout=10000 lock_timeout=5000 idle_in_transaction_session_timeout=30000

Latency in ms (client wall time, warm). Cold = first run on a new connection. Plan = the EXPLAIN ANALYZE run (server execution time, shared buffers hit+read). Partitions = audit_events partitions scanned / total.

| query | class | role | cold | p50 | p95 | p99 | n | rows | exec ms | buffers | plan shape | scans | partitions | same result |
|---|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---|---|---|---|
| users_public.lookup_by_id | lookup by id | inventory | 17.44 | 2.08 | 4.72 | 5.85 | 200 | 1 | 1.50 | 17 | Result | Index Scan users (users_pkey) |  | yes = ref.users.lookup_by_id |
| ref.users.lookup_by_id | lookup by id | admin | 7.82 | 0.50 | 1.56 | 3.55 | 200 | 1 | 0.05 | 3 | Index Scan | Index Scan users (users_pkey) |  |  |
| users_public.lookup_missing | lookup by id (empty result) | inventory | 12.87 | 1.46 | 1.93 | 2.81 | 200 | 0 | 0.86 | 16 | Result | Index Scan users (users_pkey) |  |  |
| users_public.batch_any_100 | batch 100 ANY | inventory | 19.21 | 2.82 | 4.14 | 4.71 | 200 | 100 | 1.97 | 314 | Result | Bitmap Heap Scan users; Bitmap Index Scan (users_pkey) |  | yes = ref.users.batch_any_100 |
| ref.users.batch_any_100 | batch 100 ANY | admin | 12.14 | 2.10 | 3.00 | 4.23 | 200 | 100 | 0.68 | 300 | Bitmap Heap Scan | Bitmap Heap Scan users; Bitmap Index Scan (users_pkey) |  |  |
| users_public.search_prefix_selective | name search prefix | inventory | 148.74 | 70.37 | 121.81 | 132.53 | 200 | 20 | 136.67 | 973 | Limit > Sort | Seq Scan users |  | yes = ref.users.search_prefix_selective |
| ref.users.search_prefix_selective | name search prefix | admin | 18.59 | 3.73 | 5.15 | 6.09 | 200 | 20 | 2.34 | 153 | Limit > Sort | Bitmap Heap Scan users; Bitmap Index Scan (users_name_trgm_gist) |  |  |
| users_public.search_prefix_low | name search prefix (low selectivity) | inventory | 150.16 | 96.94 | 163.82 | 191.85 | 183 | 20 | 75.24 | 973 | Limit > Sort | Seq Scan users |  | yes = ref.users.search_prefix_low |
| ref.users.search_prefix_low | name search prefix | admin | 64.29 | 37.94 | 59.80 | 68.44 | 200 | 20 | 46.73 | 18150 | Limit | Index Scan users (users_name_sort_idx) |  |  |
| users_public.search_prefix_empty | name search prefix (empty result) | inventory | 131.89 | 62.41 | 110.22 | 126.67 | 200 | 0 | 121.24 | 973 | Limit > Sort | Seq Scan users |  |  |
| users_public.search_prefix_unaccented | name search prefix (unaccented input) | inventory | 65.13 | 66.91 | 122.59 | 133.47 | 200 | 20 | 296.62 | 973 | Limit > Sort | Seq Scan users |  |  |
| users_public.search_contains | name search contains | inventory | 154.11 | 76.19 | 131.36 | 171.21 | 200 | 20 | 89.07 | 973 | Limit > Sort | Seq Scan users |  | yes = ref.users.search_contains |
| ref.users.search_contains | name search contains | admin | 22.84 | 3.08 | 4.03 | 4.74 | 200 | 20 | 1.88 | 654 | Limit | Index Scan users (users_name_sort_idx) |  |  |
| users_directory.first_page | directory keyset pagination | corebench | 155.10 | 68.99 | 123.42 | 130.72 | 200 | 50 | 96.80 | 973 | Limit > Sort | Seq Scan users |  | yes = ref.directory.first_page |
| ref.directory.first_page | directory keyset pagination | admin | 9.68 | 0.85 | 1.19 | 1.58 | 200 | 50 | 0.10 | 53 | Limit | Index Scan users (users_name_sort_idx) |  |  |
| users_directory.keyset_mid | directory keyset pagination | corebench | 178.44 | 99.75 | 179.04 | 197.59 | 175 | 50 | 98.36 | 973 | Limit > Sort | Seq Scan users |  | yes = ref.directory.keyset_mid |
| ref.directory.keyset_mid | directory keyset pagination | admin | 17.40 | 1.20 | 1.71 | 2.68 | 200 | 50 | 0.51 | 54 | Limit | Index Scan users (users_name_sort_idx) |  |  |
| users_directory.newest_first | newest-first page | corebench | 76.81 | 51.73 | 63.25 | 82.02 | 200 | 50 | 40.14 | 973 | Limit > Sort | Seq Scan users |  | yes = ref.directory.newest_first |
| ref.directory.newest_first | newest-first page | admin | 9.97 | 0.84 | 1.60 | 3.13 | 200 | 50 | 0.11 | 5 | Limit | Index Scan users (users_created_idx) |  |  |
| group_members_public.huge_group_page | group members page | corebench | 20.76 | 11.65 | 14.50 | 19.19 | 200 | 200 | 16.77 | 305 | Limit > Sort | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_pkey) |  | yes = ref.group_members.huge_group_page |
| ref.group_members.huge_group_page | group members page | admin | 8.92 | 10.06 | 14.76 | 17.38 | 200 | 200 | 0.38 | 222 | Limit | Index Scan group_members (group_members_pkey) |  |  |
| group_members_public.small_group_page | group members page | corebench | 14.14 | 2.37 | 3.08 | 4.00 | 200 | 5 | 1.71 | 18 | Limit > Sort | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_pkey) |  |  |
| group_members_public.huge_group_by_name | group members page (sorted by member name) | corebench | 304.88 | 60.70 | 95.69 | 103.37 | 200 | 50 | 149.89 | 1366 | Limit > Sort > Merge Join > Sort | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_pkey); Seq Scan users; **disk sort** |  | yes = ref.group_members.huge_group_by_name |
| ref.group_members.huge_group_by_name | group members page (sorted by member name) | admin | 18.15 | 2.72 | 4.19 | 5.16 | 200 | 50 | 2.43 | 888 | Limit > Nested Loop | Index Scan group_members (group_members_user_idx); Index Scan users (users_name_sort_idx) |  |  |
| group_members_public.groups_of_user | groups of a user | corebench | 21.71 | 5.08 | 7.65 | 10.42 | 200 | 7 | 9.57 | 104 | Limit > Sort > Hash Join > Hash | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_user_idx); Seq Scan groups |  | yes = ref.groups_of_user |
| ref.groups_of_user | groups of a user | admin | 8.74 | 0.77 | 1.11 | 1.40 | 200 | 7 | 0.34 | 32 | Limit > Sort > Nested Loop | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_user_idx); Index Scan groups (groups_pkey) |  |  |
| groups_public.search_prefix | group search prefix | corebench | 26.76 | 14.70 | 19.25 | 23.91 | 200 | 20 | 14.79 | 79 | Limit > Sort | Seq Scan groups |  | yes = ref.groups.search_prefix |
| ref.groups.search_prefix | group search prefix | admin | 38.02 | 11.39 | 18.98 | 22.62 | 200 | 20 | 11.37 | 2818 | Limit > Incremental Sort | Index Scan groups (groups_name_lower_uidx) |  |  |

## Concurrency (one plugin pool of the quota size, latency includes waiting for a connection)

| query | role | pool | workers | seconds | ops | qps | p50 | p95 | p99 | errors |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| users_public.lookup_by_id | inventory | 4 | 4 | 10.0 | 19067 | 1906.1 | 1.93 | 3.13 | 4.58 | 0 |
| users_public.lookup_by_id | inventory | 4 | 8 | 10.0 | 18972 | 1896.4 | 4.02 | 5.96 | 7.88 | 0 |
| users_public.batch_any_100 | inventory | 4 | 4 | 10.0 | 8250 | 824.6 | 4.48 | 7.77 | 10.51 | 0 |
| users_public.batch_any_100 | inventory | 4 | 8 | 10.0 | 8004 | 799.8 | 9.58 | 14.25 | 17.74 | 0 |
| users_public.search_prefix_selective | inventory | 4 | 4 | 10.1 | 416 | 41.1 | 92.86 | 140.43 | 171.07 | 0 |
| users_public.search_prefix_selective | inventory | 4 | 8 | 10.2 | 507 | 49.9 | 148.71 | 243.35 | 293.41 | 0 |
