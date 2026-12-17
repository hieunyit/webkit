# core-api-bench results: wk_bench_standard

- Run: 2026-12-17T15:22:47Z to 2026-12-17T15:30:22Z (UTC)
- PostgreSQL: PostgreSQL 16.15 (Debian 16.15-1.pgdg13+2) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
- Client: go1.26.12 linux/amd64, 16 CPUs visible
- Dataset: anchor_day=2026-12-17, audit_months=12, audit_rows=1000000, groups=5000, jobs=50000, memberships=200000, resources=500000, users=50000
- Rows: core.audit_events=1000000, core.group_members=200000, core.groups=5000, core.jobs=50000, core.plugins=14, core.users=50000, inventory.resources=500000
- Size (MB, with indexes): core.audit_events=550, core.group_members=32, core.groups=3, core.jobs=26, core.plugins=0, core.users=39, inventory.resources=266
- Settings: default_statistics_target=100, effective_cache_size=524288 8kB, effective_io_concurrency=1, enable_partition_pruning=on, huge_pages=try, jit=on, max_connections=100, max_parallel_workers_per_gather=2, plan_cache_mode=auto, random_page_cost=4, seq_page_cost=1, server_version=16.15 (Debian 16.15-1.pgdg13+2), shared_buffers=16384 8kB, work_mem=4096 kB
- Roles: webkit_plugin_corebench=connlimit=42 search_path=corebench, core_api statement_timeout=10000 lock_timeout=5000 idle_in_transaction_session_timeout=30000, webkit_plugin_inventory=connlimit=42 search_path=inventory, core_api statement_timeout=10000 lock_timeout=5000 idle_in_transaction_session_timeout=30000

Latency in ms (client wall time, warm). Cold = first run on a new connection. Plan = the EXPLAIN ANALYZE run (server execution time, shared buffers hit+read). Partitions = audit_events partitions scanned / total.

| query | class | role | cold | p50 | p95 | p99 | n | rows | exec ms | buffers | plan shape | scans | partitions | same result |
|---|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---|---|---|---|
| users_public.lookup_by_id | lookup by id | inventory | 16.02 | 1.72 | 2.40 | 3.49 | 200 | 1 | 1.26 | 17 | Result | Index Scan users (users_pkey) |  | yes = ref.users.lookup_by_id |
| ref.users.lookup_by_id | lookup by id | admin | 6.00 | 0.56 | 0.82 | 1.05 | 200 | 1 | 0.06 | 3 | Index Scan | Index Scan users (users_pkey) |  |  |
| users_public.lookup_missing | lookup by id (empty result) | inventory | 16.05 | 1.63 | 2.11 | 2.70 | 200 | 0 | 1.17 | 16 | Result | Index Scan users (users_pkey) |  |  |
| users_public.batch_any_100 | batch 100 ANY | inventory | 30.02 | 3.62 | 5.13 | 6.30 | 200 | 100 | 1.69 | 314 | Result | Bitmap Heap Scan users; Bitmap Index Scan (users_pkey) |  | yes = ref.users.batch_any_100 |
| ref.users.batch_any_100 | batch 100 ANY | admin | 12.30 | 2.17 | 3.08 | 4.87 | 200 | 100 | 0.38 | 300 | Bitmap Heap Scan | Bitmap Heap Scan users; Bitmap Index Scan (users_pkey) |  |  |
| users_public.search_prefix_selective | name search prefix | inventory | 160.72 | 69.84 | 120.98 | 130.13 | 200 | 20 | 133.16 | 973 | Limit > Sort | Seq Scan users |  | yes = ref.users.search_prefix_selective |
| ref.users.search_prefix_selective | name search prefix | admin | 17.24 | 4.00 | 6.45 | 6.91 | 200 | 20 | 2.88 | 167 | Limit > Sort | Bitmap Heap Scan users; Bitmap Index Scan (users_name_trgm_gist) |  |  |
| users_public.search_prefix_low | name search prefix (low selectivity) | inventory | 183.01 | 104.86 | 164.76 | 235.47 | 172 | 20 | 74.89 | 973 | Limit > Sort | Seq Scan users |  | yes = ref.users.search_prefix_low |
| ref.users.search_prefix_low | name search prefix | admin | 66.11 | 32.78 | 54.04 | 67.67 | 200 | 20 | 34.85 | 18150 | Limit | Index Scan users (users_name_sort_idx) |  |  |
| users_public.search_prefix_empty | name search prefix (empty result) | inventory | 121.58 | 57.84 | 104.13 | 108.48 | 200 | 0 | 65.66 | 973 | Limit > Sort | Seq Scan users |  |  |
| users_public.search_prefix_unaccented | name search prefix (unaccented input) | inventory | 119.45 | 64.68 | 115.93 | 122.15 | 200 | 20 | 55.85 | 973 | Limit > Sort | Seq Scan users |  |  |
| users_public.search_contains | name search contains | inventory | 142.40 | 71.53 | 130.54 | 175.29 | 200 | 20 | 60.13 | 973 | Limit > Sort | Seq Scan users |  | yes = ref.users.search_contains |
| ref.users.search_contains | name search contains | admin | 17.77 | 3.03 | 3.87 | 4.56 | 200 | 20 | 3.25 | 654 | Limit | Index Scan users (users_name_sort_idx) |  |  |
| users_directory.first_page | directory keyset pagination | corebench | 134.99 | 66.04 | 118.97 | 124.01 | 200 | 50 | 62.62 | 973 | Limit > Sort | Seq Scan users |  | yes = ref.directory.first_page |
| ref.directory.first_page | directory keyset pagination | admin | 10.29 | 0.82 | 1.22 | 1.56 | 200 | 50 | 0.17 | 53 | Limit | Index Scan users (users_name_sort_idx) |  |  |
| users_directory.keyset_mid | directory keyset pagination | corebench | 184.88 | 76.27 | 165.42 | 181.63 | 200 | 50 | 108.89 | 973 | Limit > Sort | Seq Scan users |  | yes = ref.directory.keyset_mid |
| ref.directory.keyset_mid | directory keyset pagination | admin | 11.40 | 1.16 | 1.70 | 2.76 | 200 | 50 | 0.45 | 54 | Limit | Index Scan users (users_name_sort_idx) |  |  |
| users_directory.newest_first | newest-first page | corebench | 72.04 | 30.99 | 55.09 | 59.22 | 200 | 50 | 45.90 | 973 | Limit > Sort | Seq Scan users |  | yes = ref.directory.newest_first |
| ref.directory.newest_first | newest-first page | admin | 7.42 | 0.71 | 1.06 | 1.87 | 200 | 50 | 0.09 | 5 | Limit | Index Scan users (users_created_idx) |  |  |
| group_members_public.huge_group_page | group members page | corebench | 14.11 | 11.25 | 14.21 | 20.05 | 200 | 200 | 15.47 | 305 | Limit > Sort | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_pkey) |  | yes = ref.group_members.huge_group_page |
| ref.group_members.huge_group_page | group members page | admin | 7.78 | 9.34 | 11.39 | 13.41 | 200 | 200 | 0.37 | 222 | Limit | Index Scan group_members (group_members_pkey) |  |  |
| group_members_public.small_group_page | group members page | corebench | 12.69 | 2.42 | 3.40 | 4.04 | 200 | 5 | 1.71 | 18 | Limit > Sort | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_pkey) |  |  |
| group_members_public.huge_group_by_name | group members page (sorted by member name) | corebench | 320.00 | 57.77 | 90.60 | 94.27 | 200 | 50 | 177.35 | 1366 | Limit > Sort > Merge Join > Sort | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_pkey); Seq Scan users; **disk sort** |  | yes = ref.group_members.huge_group_by_name |
| ref.group_members.huge_group_by_name | group members page (sorted by member name) | admin | 21.03 | 2.69 | 4.30 | 6.04 | 200 | 50 | 1.62 | 888 | Limit > Nested Loop | Index Scan group_members (group_members_user_idx); Index Scan users (users_name_sort_idx) |  |  |
| group_members_public.groups_of_user | groups of a user | corebench | 17.69 | 4.95 | 7.78 | 8.97 | 200 | 7 | 5.90 | 104 | Limit > Sort > Hash Join > Hash | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_user_idx); Seq Scan groups |  | yes = ref.groups_of_user |
| ref.groups_of_user | groups of a user | admin | 12.21 | 0.83 | 1.26 | 1.78 | 200 | 7 | 0.26 | 32 | Limit > Sort > Nested Loop | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_user_idx); Index Scan groups (groups_pkey) |  |  |
| inventory.join_users_public_50 | plugin table JOIN users_public LIMIT 50 | inventory | 431.93 | 227.02 | 399.96 | 506.91 | 82 | 50 | 750.76 | 978 | Limit > Nested Loop > Materialize | Index Scan resources (resources_created_idx); Seq Scan users |  | yes = ref.inventory.join_users_50 |
| inventory.two_step_ids_then_any_50 | plugin table page then users_public ANY (two-step) | inventory | 20.73 | 3.59 | 4.91 | 7.19 | 200 | 50 | 1.56 | 148 | Limit ; Result | Index Scan resources (resources_created_idx); Bitmap Heap Scan users; Bitmap Index Scan (users_pkey) |  | yes = inventory.join_users_public_50 |
| ref.inventory.join_users_50 | plugin table JOIN users_public LIMIT 50 | admin | 18.70 | 1.22 | 1.98 | 4.75 | 200 | 50 | 0.70 | 155 | Limit > Nested Loop > Memoize | Index Scan resources (resources_created_idx); Index Scan users (users_pkey) |  |  |
| inventory.join_filter_owner_name_50 | plugin table JOIN users_public, filter on owner name before LIMIT | inventory | 545.80 | 183.57 | 320.69 | 337.09 | 101 | 50 | 176.03 | 61517 | Limit > Sort > Nested Loop | Bitmap Heap Scan resources; Bitmap Index Scan (idx_resources_owner); Seq Scan users |  | yes = ref.inventory.join_filter_owner_name_50 |
| ref.inventory.join_filter_owner_name_50 | plugin table JOIN users_public, filter on owner name before LIMIT | admin | 43.79 | 5.96 | 8.83 | 9.52 | 200 | 50 | 4.70 | 1357 | Limit > Nested Loop > Memoize | Index Scan resources (resources_created_idx); Index Scan users (users_pkey) |  |  |
| stats_audit_daily.30d_by_module | stats_audit_daily 30 days | corebench | 1442.49 | 653.19 | 988.25 | 1316.44 | 30 | 217 | 1089.46 | 22938 | Sort > HashedAggregate > Append | Seq Scan audit_events_* x17 | 17/17 | yes = ref.audit.30d_by_module |
| ref.audit.30d_by_module | stats_audit_daily 30 days | admin | 118.86 | 89.36 | 103.95 | 115.34 | 200 | 217 | 108.69 | 2927 | Sort > HashedAggregate > Gather > HashedAggregate > Append | Seq Scan audit_events_* x6 | 6/17 |  |
| stats_logins_daily.30d | stats_logins_daily 30 days | corebench | 860.97 | 457.98 | 674.97 | 833.70 | 43 | 62 | 480.77 | 26001 | Sort > HashedAggregate > Append | Bitmap Heap Scan audit_events_* x13; Bitmap Index Scan (audit_events_2025_12_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_01_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_02_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_03_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_04_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_05_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_06_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_07_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_08_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_09_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_10_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_11_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_12_action_occurred_at_idx); Seq Scan audit_events_* x4 | 17/17 | yes = ref.logins.30d |
| ref.logins.30d | stats_logins_daily 30 days | admin | 119.11 | 37.49 | 57.65 | 60.72 | 200 | 62 | 36.23 | 2184 | Sort > HashedAggregate > Append | Bitmap Heap Scan audit_events_* x2; Bitmap Index Scan (audit_events_2026_11_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_12_action_occurred_at_idx); Seq Scan audit_events_* x4 | 6/17 |  |
| stats_users_by_status | stats_users_by_status | corebench | 21.35 | 18.19 | 23.70 | 34.60 | 200 | 5 | 19.43 | 58 | SortedAggregate | Index Only Scan users (users_status_idx) |  | yes = ref.users_by_status |
| ref.users_by_status | stats_users_by_status | admin | 25.20 | 13.30 | 29.33 | 34.08 | 200 | 5 | 28.81 | 44 | SortedAggregate | Index Only Scan users (users_status_idx) |  |  |
| stats_jobs | stats_jobs | corebench | 87.90 | 34.62 | 56.02 | 73.56 | 200 | 60 | 39.55 | 1154 | Sort > HashedAggregate | Seq Scan jobs |  | yes = ref.jobs |
| ref.jobs | stats_jobs | admin | 60.34 | 38.28 | 57.19 | 77.82 | 200 | 60 | 31.95 | 1140 | Sort > HashedAggregate | Seq Scan jobs |  |  |
| stats_plugins | stats_plugins | corebench | 11.02 | 1.84 | 3.28 | 4.84 | 200 | 5 | 1.33 | 15 | Sort > HashedAggregate | Seq Scan plugins |  | yes = ref.plugins |
| ref.plugins | stats_plugins | admin | 5.43 | 0.57 | 1.06 | 3.05 | 200 | 5 | 0.09 | 1 | Sort > HashedAggregate | Seq Scan plugins |  |  |
| group_member_counts.10_groups | group member counts (10 biggest groups) | corebench | 143.85 | 33.10 | 56.30 | 61.81 | 200 | 10 | 58.63 | 1906 | Sort > HashedAggregate | Seq Scan group_members |  | yes = ref.group_member_counts.10_groups |
| ref.group_member_counts.10_groups | group member counts (10 biggest groups) | admin | 55.06 | 40.83 | 58.60 | 67.13 | 200 | 10 | 71.32 | 1899 | SortedAggregate > Gather Merge > Sort > HashedAggregate | Seq Scan group_members |  |  |
| groups_public.search_prefix | group search prefix | corebench | 27.52 | 11.45 | 16.80 | 18.34 | 200 | 20 | 7.79 | 79 | Limit > Sort | Seq Scan groups |  | yes = ref.groups.search_prefix |
| ref.groups.search_prefix | group search prefix | admin | 25.82 | 11.52 | 15.02 | 20.36 | 200 | 20 | 10.19 | 2818 | Limit > Incremental Sort | Index Scan groups (groups_name_lower_uidx) |  |  |

## Concurrency (one plugin pool of the quota size, latency includes waiting for a connection)

| query | role | pool | workers | seconds | ops | qps | p50 | p95 | p99 | errors |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| users_public.lookup_by_id | inventory | 4 | 4 | 10.0 | 18057 | 1805.4 | 2.00 | 3.66 | 5.21 | 0 |
| users_public.lookup_by_id | inventory | 4 | 8 | 10.0 | 19154 | 1913.8 | 3.94 | 6.13 | 7.82 | 0 |
| users_public.batch_any_100 | inventory | 4 | 4 | 10.0 | 7989 | 798.1 | 4.62 | 8.08 | 10.54 | 0 |
| users_public.batch_any_100 | inventory | 4 | 8 | 10.0 | 8089 | 808.2 | 9.54 | 13.98 | 16.76 | 0 |
| users_public.search_prefix_selective | inventory | 4 | 4 | 10.1 | 468 | 46.3 | 75.04 | 126.67 | 172.18 | 0 |
| users_public.search_prefix_selective | inventory | 4 | 8 | 10.2 | 486 | 47.5 | 157.72 | 228.11 | 251.30 | 0 |
| inventory.join_users_public_50 | inventory | 4 | 4 | 10.3 | 126 | 12.2 | 291.01 | 487.68 | 541.77 | 0 |
| inventory.join_users_public_50 | inventory | 4 | 8 | 10.6 | 142 | 13.4 | 568.28 | 800.89 | 920.09 | 0 |
| inventory.two_step_ids_then_any_50 | inventory | 4 | 4 | 10.0 | 7260 | 725.6 | 5.07 | 9.02 | 12.15 | 0 |
| inventory.two_step_ids_then_any_50 | inventory | 4 | 8 | 10.0 | 7758 | 774.7 | 9.92 | 14.87 | 18.29 | 0 |
