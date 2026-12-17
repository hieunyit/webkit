# core-api-bench results: wk_bench_dir_after

- Run: 2026-12-17T19:07:11Z to 2026-12-17T19:14:03Z (UTC)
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
| users_public.lookup_by_id | lookup by id | inventory | 18.45 | 2.20 | 2.86 | 3.38 | 200 | 1 | 2.33 | 17 | Result | Index Scan users (users_pkey) |  | yes = ref.users.lookup_by_id |
| ref.users.lookup_by_id | lookup by id | admin | 10.64 | 0.74 | 1.06 | 1.59 | 200 | 1 | 0.08 | 3 | Index Scan | Index Scan users (users_pkey) |  |  |
| users_public.lookup_missing | lookup by id (empty result) | inventory | 17.00 | 2.05 | 2.46 | 2.90 | 200 | 0 | 1.23 | 16 | Result | Index Scan users (users_pkey) |  |  |
| users_public.batch_any_100 | batch 100 ANY | inventory | 23.40 | 3.93 | 5.32 | 6.32 | 200 | 100 | 2.59 | 314 | Result | Bitmap Heap Scan users; Bitmap Index Scan (users_pkey) |  | yes = ref.users.batch_any_100 |
| ref.users.batch_any_100 | batch 100 ANY | admin | 13.52 | 2.32 | 3.41 | 5.64 | 200 | 100 | 1.07 | 300 | Bitmap Heap Scan | Bitmap Heap Scan users; Bitmap Index Scan (users_pkey) |  |  |
| users_public.search_prefix_selective | name search prefix | inventory | 150.06 | 73.50 | 123.51 | 140.41 | 200 | 20 | 60.57 | 973 | Limit > Sort | Seq Scan users |  | yes = ref.users.search_prefix_selective |
| ref.users.search_prefix_selective | name search prefix | admin | 25.27 | 3.52 | 4.03 | 4.41 | 200 | 20 | 2.50 | 154 | Limit > Sort | Bitmap Heap Scan users; Bitmap Index Scan (users_name_trgm_gist) |  |  |
| users_public.search_prefix_low | name search prefix (low selectivity) | inventory | 194.91 | 88.31 | 167.66 | 177.78 | 200 | 20 | 78.19 | 973 | Limit > Sort | Seq Scan users |  | yes = ref.users.search_prefix_low |
| ref.users.search_prefix_low | name search prefix | admin | 70.33 | 32.62 | 55.12 | 58.08 | 200 | 20 | 27.00 | 18150 | Limit | Index Scan users (users_name_sort_idx) |  |  |
| users_public.search_prefix_empty | name search prefix (empty result) | inventory | 132.53 | 61.59 | 108.68 | 114.16 | 200 | 0 | 126.23 | 973 | Limit > Sort | Seq Scan users |  |  |
| users_public.search_prefix_unaccented | name search prefix (unaccented input) | inventory | 155.90 | 67.67 | 126.02 | 182.03 | 200 | 20 | 58.93 | 973 | Limit > Sort | Seq Scan users |  |  |
| users_public.search_contains | name search contains | inventory | 139.37 | 68.51 | 127.30 | 135.97 | 200 | 20 | 81.02 | 973 | Limit > Sort | Seq Scan users |  | yes = ref.users.search_contains |
| ref.users.search_contains | name search contains | admin | 16.74 | 3.19 | 3.88 | 4.78 | 200 | 20 | 1.97 | 654 | Limit | Index Scan users (users_name_sort_idx) |  |  |
| users_directory.first_page | directory keyset pagination | corebench | 112.74 | 68.96 | 120.13 | 155.34 | 200 | 50 | 77.92 | 973 | Limit > Sort | Seq Scan users |  | yes = ref.directory.first_page |
| ref.directory.first_page | directory keyset pagination | admin | 12.20 | 0.94 | 1.32 | 1.64 | 200 | 50 | 0.21 | 53 | Limit | Index Scan users (users_name_sort_idx) |  |  |
| users_directory.keyset_mid | directory keyset pagination | corebench | 214.52 | 95.63 | 174.75 | 199.06 | 197 | 50 | 157.71 | 973 | Limit > Sort | Seq Scan users |  | yes = ref.directory.keyset_mid |
| ref.directory.keyset_mid | directory keyset pagination | admin | 15.43 | 1.23 | 1.90 | 2.30 | 200 | 50 | 0.56 | 54 | Limit | Index Scan users (users_name_sort_idx) |  |  |
| users_directory.newest_first | newest-first page | corebench | 72.11 | 32.83 | 56.94 | 68.43 | 200 | 50 | 40.07 | 973 | Limit > Sort | Seq Scan users |  | yes = ref.directory.newest_first |
| ref.directory.newest_first | newest-first page | admin | 10.58 | 0.80 | 1.20 | 1.35 | 200 | 50 | 0.10 | 5 | Limit | Index Scan users (users_created_idx) |  |  |
| group_members_public.huge_group_page | group members page | corebench | 26.59 | 12.42 | 17.57 | 22.25 | 200 | 200 | 19.29 | 305 | Limit > Sort | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_pkey) |  | yes = ref.group_members.huge_group_page |
| ref.group_members.huge_group_page | group members page | admin | 8.50 | 10.38 | 14.09 | 17.16 | 200 | 200 | 0.37 | 222 | Limit | Index Scan group_members (group_members_pkey) |  |  |
| group_members_public.small_group_page | group members page | corebench | 14.35 | 2.60 | 3.59 | 4.34 | 200 | 5 | 1.86 | 18 | Limit > Sort | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_pkey) |  |  |
| group_members_public.huge_group_by_name | group members page (sorted by member name) | corebench | 321.36 | 67.88 | 99.41 | 125.32 | 200 | 50 | 172.57 | 1366 | Limit > Sort > Merge Join > Sort | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_pkey); Seq Scan users; **disk sort** |  | yes = ref.group_members.huge_group_by_name |
| ref.group_members.huge_group_by_name | group members page (sorted by member name) | admin | 21.64 | 2.94 | 4.19 | 4.33 | 200 | 50 | 0.70 | 888 | Limit > Nested Loop | Index Scan group_members (group_members_user_idx); Index Scan users (users_name_sort_idx) |  |  |
| group_members_public.groups_of_user | groups of a user | corebench | 18.62 | 5.05 | 6.08 | 6.87 | 200 | 7 | 6.38 | 104 | Limit > Sort > Hash Join > Hash | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_user_idx); Seq Scan groups |  | yes = ref.groups_of_user |
| ref.groups_of_user | groups of a user | admin | 13.39 | 0.79 | 1.19 | 1.72 | 200 | 7 | 0.24 | 32 | Limit > Sort > Nested Loop | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_user_idx); Index Scan groups (groups_pkey) |  |  |
| groups_public.search_prefix | group search prefix | corebench | 24.47 | 13.99 | 19.42 | 24.93 | 200 | 20 | 15.98 | 79 | Limit > Sort | Seq Scan groups |  | yes = ref.groups.search_prefix |
| ref.groups.search_prefix | group search prefix | admin | 19.70 | 11.80 | 19.95 | 21.34 | 200 | 20 | 8.88 | 2818 | Limit > Incremental Sort | Index Scan groups (groups_name_lower_uidx) |  |  |
| users_search.selective | name search prefix | corebench | 25.94 | 2.60 | 3.32 | 3.93 | 200 | 20 | 3.69 | 22 | Function Scan |  |  | yes = ref.users_search.selective |
| ref.users_search.selective | name search prefix | admin | 999.60 | 359.49 | 647.35 | 751.37 | 49 | 20 | 928.78 | 959 | Limit > Sort | Seq Scan users |  |  |
| users_search.low | name search prefix (low selectivity) | corebench | 24.52 | 3.68 | 4.65 | 5.86 | 200 | 20 | 2.73 | 28 | Function Scan |  |  | yes = ref.users_search.low |
| ref.users_search.low | name search prefix (low selectivity) | admin | 23.25 | 123.80 | 271.99 | 298.57 | 134 | 20 | 6.86 | 247 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| users_search.empty | name search prefix (empty result) | corebench | 22.49 | 3.41 | 4.04 | 4.89 | 200 | 0 | 2.48 | 42 | Function Scan |  |  | yes = ref.users_search.empty |
| ref.users_search.empty | name search prefix (empty result) | admin | 910.28 | 189.81 | 355.85 | 368.62 | 97 | 0 | 476.00 | 959 | Limit > Sort | Seq Scan users |  |  |
| users_search.unaccented | name search prefix (unaccented input) | corebench | 22.08 | 2.90 | 4.29 | 5.41 | 200 | 20 | 2.08 | 22 | Function Scan |  |  | yes = ref.users_search.unaccented |
| ref.users_search.unaccented | name search prefix (unaccented input) | admin | 27.81 | 170.33 | 313.89 | 362.14 | 108 | 20 | 16.04 | 455 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| users_search.word | name search word prefix | corebench | 26.70 | 6.71 | 10.54 | 12.71 | 200 | 20 | 5.52 | 41 | Function Scan |  |  | yes = ref.users_search.word |
| ref.users_search.word | name search word prefix | admin | 13.87 | 16.83 | 21.86 | 31.56 | 200 | 20 | 0.63 | 18 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| users_page.first_page | directory keyset pagination | corebench | 19.81 | 2.59 | 3.57 | 4.46 | 200 | 50 | 5.11 | 20 | Function Scan |  |  | yes = ref.users_page.first_page |
| ref.users_page.first_page | directory keyset pagination | admin | 10.84 | 0.85 | 1.14 | 1.35 | 200 | 50 | 0.08 | 4 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| users_page.keyset_mid | directory keyset pagination | corebench | 22.61 | 2.72 | 3.80 | 4.36 | 200 | 50 | 1.89 | 20 | Function Scan |  |  | yes = ref.users_page.keyset_mid |
| ref.users_page.keyset_mid | directory keyset pagination | admin | 16.05 | 1.03 | 1.38 | 1.94 | 200 | 50 | 0.10 | 4 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| groups_search.prefix | group search prefix | corebench | 23.03 | 4.63 | 5.63 | 6.78 | 200 | 20 | 3.71 | 72 | Function Scan |  |  | yes = ref.groups_search.prefix |
| ref.groups_search.prefix | group search prefix | admin | 11.13 | 3.67 | 6.00 | 6.72 | 200 | 20 | 4.59 | 56 | Limit | Index Only Scan groups (groups_name_fold_idx) |  |  |
| groups_page.first_page | group pagination | corebench | 16.92 | 2.41 | 3.06 | 3.49 | 200 | 100 | 1.52 | 18 | Function Scan |  |  | yes = ref.groups_page.first_page |
| ref.groups_page.first_page | group pagination | admin | 7.10 | 0.90 | 1.19 | 1.50 | 200 | 100 | 0.13 | 4 | Limit | Index Only Scan groups (groups_name_fold_idx) |  |  |
| group_members_page.huge_group | group members page | corebench | 20.53 | 2.67 | 3.49 | 4.12 | 200 | 200 | 1.72 | 236 | Function Scan |  |  | yes = ref.group_members.huge_group_page |
| group_members_page.small_group | group members page | corebench | 13.48 | 1.99 | 2.75 | 2.91 | 200 | 5 | 1.51 | 18 | Function Scan |  |  | yes = ref.group_members.small_group_page |
| ref.group_members.small_group_page | group members page | admin | 4.21 | 0.75 | 0.98 | 1.33 | 200 | 5 | 0.17 | 4 | Limit > Sort | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_pkey) |  |  |
| group_members_page.huge_group_with_names | group members page (with names, two-step) | corebench | 29.10 | 8.50 | 11.04 | 14.54 | 200 | 200 | 6.52 | 825 | Function Scan ; Subquery Scan | Bitmap Heap Scan users; Bitmap Index Scan (users_pkey) |  |  |
| user_groups_page.many_groups | groups of a user | corebench | 17.59 | 2.24 | 2.77 | 3.25 | 200 | 7 | 1.43 | 25 | Function Scan |  |  | yes = ref.user_groups_page.many_groups |
| ref.user_groups_page.many_groups | groups of a user | admin | 10.23 | 0.83 | 1.15 | 1.60 | 200 | 7 | 0.26 | 11 | Limit > Sort | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_user_idx) |  |  |
| group_has_member.huge_group | membership check | corebench | 17.65 | 2.27 | 3.12 | 3.55 | 200 | 1 | 1.52 | 18 | Result |  |  | yes = ref.group_has_member.huge_group |
| ref.group_has_member.huge_group | membership check | admin | 7.64 | 0.79 | 1.12 | 1.26 | 200 | 1 | 0.11 | 4 | Result | Index Scan group_members (group_members_pkey) |  |  |

## Concurrency (one plugin pool of the quota size, latency includes waiting for a connection)

| query | role | pool | workers | seconds | ops | qps | p50 | p95 | p99 | errors |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| users_public.lookup_by_id | inventory | 4 | 4 | 10.0 | 18800 | 1879.7 | 2.02 | 2.95 | 3.92 | 0 |
| users_public.lookup_by_id | inventory | 4 | 8 | 10.0 | 18235 | 1822.5 | 4.25 | 5.78 | 6.91 | 0 |
| users_public.batch_any_100 | inventory | 4 | 4 | 10.0 | 8954 | 895.1 | 4.26 | 6.55 | 7.91 | 0 |
| users_public.batch_any_100 | inventory | 4 | 8 | 10.0 | 8479 | 847.2 | 9.19 | 12.53 | 14.82 | 0 |
| users_public.search_prefix_selective | inventory | 4 | 4 | 10.1 | 491 | 48.8 | 71.42 | 124.75 | 167.00 | 0 |
| users_public.search_prefix_selective | inventory | 4 | 8 | 10.1 | 495 | 48.9 | 150.70 | 231.28 | 274.22 | 0 |
| users_search.selective | corebench | 4 | 4 | 10.0 | 11943 | 1193.9 | 3.16 | 4.60 | 5.79 | 0 |
| users_search.selective | corebench | 4 | 8 | 10.0 | 12117 | 1210.9 | 6.43 | 8.65 | 10.06 | 0 |
| users_page.first_page | corebench | 4 | 4 | 10.0 | 14666 | 1466.1 | 2.59 | 3.82 | 4.91 | 0 |
| users_page.first_page | corebench | 4 | 8 | 10.0 | 12834 | 1282.6 | 6.02 | 8.07 | 9.54 | 0 |
| group_members_page.huge_group | corebench | 4 | 4 | 10.0 | 11823 | 1181.8 | 3.20 | 4.86 | 6.16 | 0 |
| group_members_page.huge_group | corebench | 4 | 8 | 10.0 | 12263 | 1225.4 | 6.26 | 8.93 | 10.89 | 0 |
