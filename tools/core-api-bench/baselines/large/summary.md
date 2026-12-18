# core-api-bench results: wk_bench_large

- Run: 2026-12-18T05:34:11Z to 2026-12-18T06:16:20Z (UTC)
- PostgreSQL: PostgreSQL 16.15 (Debian 16.15-1.pgdg13+2) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
- Client: go1.26.12 linux/amd64, 16 CPUs visible
- Dataset: anchor_day=2026-12-18, audit_months=24, audit_rows=10000000, groups=50000, jobs=500000, memberships=2000000, resources=5000000, users=500000
- Rows: core.audit_events=10000000, core.group_members=2000000, core.groups=50000, core.jobs=500000, core.plugins=14, core.users=500000, inventory.resources=5000000
- Size (MB, with indexes): core.audit_events=5398, core.group_members=311, core.groups=24, core.jobs=259, core.plugins=0, core.users=510, inventory.resources=2563
- Settings: default_statistics_target=100, effective_cache_size=524288 8kB, effective_io_concurrency=1, enable_partition_pruning=on, huge_pages=try, jit=on, max_connections=100, max_parallel_workers_per_gather=2, plan_cache_mode=auto, random_page_cost=4, seq_page_cost=1, server_version=16.15 (Debian 16.15-1.pgdg13+2), shared_buffers=16384 8kB, work_mem=4096 kB
- Roles: webkit_plugin_corebench=connlimit=42 search_path=corebench, core_api statement_timeout=10000 lock_timeout=5000 idle_in_transaction_session_timeout=30000, webkit_plugin_inventory=connlimit=42 search_path=inventory, core_api statement_timeout=10000 lock_timeout=5000 idle_in_transaction_session_timeout=30000

Latency in ms (client wall time, warm). Cold = first run on a new connection. Plan = the EXPLAIN ANALYZE run (server execution time, shared buffers hit+read). Partitions = audit_events partitions scanned / total.

| query | class | role | cold | p50 | p95 | p99 | n | rows | exec ms | buffers | plan shape | scans | partitions | same result |
|---|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---|---|---|---|
| users_public.lookup_by_id | lookup by id | inventory | 20.45 | 2.01 | 2.84 | 3.59 | 200 | 1 | 2.34 | 18 | Result | Index Scan users (users_pkey) |  | yes = ref.users.lookup_by_id |
| ref.users.lookup_by_id | lookup by id | admin | 12.36 | 0.76 | 1.17 | 1.91 | 200 | 1 | 0.11 | 4 | Index Scan | Index Scan users (users_pkey) |  |  |
| users_public.lookup_missing | lookup by id (empty result) | inventory | 16.46 | 2.19 | 2.94 | 3.35 | 200 | 0 | 1.18 | 17 | Result | Index Scan users (users_pkey) |  |  |
| users_public.batch_any_100 | batch 100 ANY | inventory | 34.25 | 4.04 | 5.68 | 6.98 | 200 | 100 | 2.90 | 414 | Result | Bitmap Heap Scan users; Bitmap Index Scan (users_pkey) |  | yes = ref.users.batch_any_100 |
| ref.users.batch_any_100 | batch 100 ANY | admin | 18.96 | 2.60 | 3.99 | 5.44 | 200 | 100 | 0.93 | 400 | Bitmap Heap Scan | Bitmap Heap Scan users; Bitmap Index Scan (users_pkey) |  |  |
| users_public.search_prefix_selective | name search prefix | inventory | 1033.89 | 540.74 | 851.79 | 1024.81 | 35 | 20 | 625.71 | 9639 | Limit > Sort | Seq Scan users |  | yes = ref.users.search_prefix_selective |
| ref.users.search_prefix_selective | name search prefix | admin | 51.56 | 17.02 | 21.79 | 26.38 | 200 | 20 | 12.75 | 1044 | Limit > Sort | Bitmap Heap Scan users; Bitmap Index Scan (users_name_trgm_gist) |  |  |
| users_public.search_prefix_low | name search prefix (low selectivity) | inventory | 1685.58 | 809.99 | 1303.97 | 1504.54 | 30 | 20 | 802.50 | 9639 | Limit > Sort | Seq Scan users |  | yes = ref.users.search_prefix_low |
| ref.users.search_prefix_low | name search prefix | admin | 800.73 | 320.00 | 511.77 | 537.17 | 60 | 20 | 295.70 | 182296 | Limit | Index Scan users (users_name_sort_idx) |  |  |
| users_public.search_prefix_empty | name search prefix (empty result) | inventory | 834.51 | 578.79 | 1029.69 | 1063.53 | 32 | 0 | 570.28 | 9639 | Limit > Sort | Seq Scan users |  |  |
| users_public.search_prefix_unaccented | name search prefix (unaccented input) | inventory | 1043.89 | 517.53 | 958.34 | 997.42 | 35 | 20 | 613.04 | 9639 | Limit > Sort | Seq Scan users |  |  |
| users_public.search_contains | name search contains | inventory | 952.65 | 600.11 | 1035.76 | 1117.09 | 31 | 20 | 978.06 | 9639 | Limit > Sort | Seq Scan users |  | yes = ref.users.search_contains |
| ref.users.search_contains | name search contains | admin | 40.11 | 13.08 | 22.21 | 26.85 | 200 | 20 | 7.56 | 3965 | Limit | Index Scan users (users_name_sort_idx) |  |  |
| users_directory.first_page | directory keyset pagination | corebench | 733.66 | 519.46 | 809.92 | 905.84 | 37 | 50 | 855.07 | 9639 | Limit > Sort | Seq Scan users |  | yes = ref.directory.first_page |
| ref.directory.first_page | directory keyset pagination | admin | 10.43 | 0.75 | 1.16 | 1.53 | 200 | 50 | 0.13 | 53 | Limit | Index Scan users (users_name_sort_idx) |  |  |
| users_directory.keyset_mid | directory keyset pagination | corebench | 1367.02 | 831.57 | 1315.23 | 1321.17 | 30 | 50 | 1042.40 | 9639 | Limit > Sort | Seq Scan users |  | yes = ref.directory.keyset_mid |
| ref.directory.keyset_mid | directory keyset pagination | admin | 13.37 | 0.96 | 1.56 | 2.68 | 200 | 50 | 0.30 | 54 | Limit | Index Scan users (users_name_sort_idx) |  |  |
| users_directory.newest_first | newest-first page | corebench | 597.65 | 312.49 | 553.01 | 565.00 | 59 | 50 | 462.00 | 9639 | Limit > Sort | Seq Scan users |  | yes = ref.directory.newest_first |
| ref.directory.newest_first | newest-first page | admin | 19.77 | 1.01 | 2.35 | 3.56 | 200 | 50 | 0.08 | 5 | Limit | Index Scan users (users_created_idx) |  |  |
| group_members_public.huge_group_page | group members page | corebench | 183.60 | 77.06 | 106.13 | 143.09 | 200 | 200 | 77.70 | 2790 | Limit > Sort | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_pkey) |  | yes = ref.group_members.huge_group_page |
| ref.group_members.huge_group_page | group members page | admin | 7.03 | 56.35 | 80.77 | 92.20 | 200 | 200 | 0.34 | 227 | Limit | Index Scan group_members (group_members_pkey) |  |  |
| group_members_public.small_group_page | group members page | corebench | 13.50 | 1.38 | 2.77 | 4.94 | 200 | 4 | 0.93 | 18 | Limit > Sort | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_pkey) |  |  |
| group_members_public.huge_group_by_name | group members page (sorted by member name) | corebench | 1367.83 | 1086.54 | 1270.07 | 1402.09 | 30 | 50 | 2054.20 | 13217 | Limit > Sort > Merge Join > Sort > Materialize > Sort | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_pkey); Seq Scan users; **disk sort**; **disk sort** |  | yes = ref.group_members.huge_group_by_name |
| ref.group_members.huge_group_by_name | group members page (sorted by member name) | admin | 33.93 | 2.58 | 4.20 | 4.63 | 200 | 50 | 1.25 | 540 | Limit > Nested Loop | Index Scan group_members (group_members_pkey); Index Scan users (users_name_sort_idx) |  |  |
| group_members_public.groups_of_user | groups of a user | corebench | 189.14 | 23.94 | 31.82 | 44.55 | 200 | 15 | 43.43 | 690 | Limit > Sort > Hash Join > Hash | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_user_idx); Seq Scan groups |  | yes = ref.groups_of_user |
| ref.groups_of_user | groups of a user | admin | 33.79 | 1.01 | 1.72 | 2.83 | 200 | 15 | 0.30 | 64 | Limit > Sort > Nested Loop | Index Scan group_members (group_members_user_idx); Index Scan groups (groups_pkey) |  |  |
| inventory.join_users_public_50 | plugin table JOIN users_public LIMIT 50 | inventory | 5118.18 | 4507.39 | 5220.56 | 5764.40 | 30 | 50 | 8300.25 | 9644 | Limit > Nested Loop > Materialize | Index Scan resources (resources_created_idx); Seq Scan users |  | yes = ref.inventory.join_users_50 |
| inventory.two_step_ids_then_any_50 | plugin table page then users_public ANY (two-step) | inventory | 27.57 | 4.67 | 7.44 | 8.88 | 200 | 50 | 1.84 | 217 | Limit ; Result | Index Scan resources (resources_created_idx); Bitmap Heap Scan users; Bitmap Index Scan (users_pkey) |  | yes = inventory.join_users_public_50 |
| ref.inventory.join_users_50 | plugin table JOIN users_public LIMIT 50 | admin | 24.53 | 1.43 | 2.12 | 4.31 | 200 | 50 | 1.10 | 205 | Limit > Nested Loop > Memoize | Index Scan resources (resources_created_idx); Index Scan users (users_pkey) |  |  |
| inventory.join_filter_owner_name_50 | plugin table JOIN users_public, filter on owner name before LIMIT | inventory | 3389.97 | 1963.15 | 3157.93 | 3398.90 | 30 | 50 | 3855.65 | 9658 | Limit > Nested Loop > Materialize | Index Scan resources (resources_created_idx); Seq Scan users |  | yes = ref.inventory.join_filter_owner_name_50 |
| ref.inventory.join_filter_owner_name_50 | plugin table JOIN users_public, filter on owner name before LIMIT | admin | 71.71 | 7.26 | 11.24 | 13.23 | 200 | 50 | 5.34 | 2043 | Limit > Nested Loop > Memoize | Index Scan resources (resources_created_idx); Index Scan users (users_pkey) |  |  |
| stats_audit_daily.30d_by_module | stats_audit_daily 30 days | corebench | 10384.83 | 7189.71 | 9038.19 | 9505.59 | 30 | 217 | 7950.76 | 229882 | SortedAggregate > Sort > HashedAggregate > Append | Seq Scan audit_events_* x29 | 29/29 | yes = ref.audit.30d_by_module |
| ref.audit.30d_by_module | stats_audit_daily 30 days | admin | 325.85 | 231.63 | 278.69 | 289.79 | 86 | 217 | 266.37 | 14888 | SortedAggregate > Gather Merge > Sort > HashedAggregate > Append | Seq Scan audit_events_* x6 | 6/29 |  |
| stats_logins_daily.30d | stats_logins_daily 30 days | corebench | 14611.91 | 4468.72 | 5372.42 | 5593.41 | 30 | 62 | 4473.51 | 259817 | Sort > HashedAggregate > Append | Bitmap Heap Scan audit_events_* x25; Bitmap Index Scan (audit_events_2024_12_action_occurred_at_idx); Bitmap Index Scan (audit_events_2025_01_action_occurred_at_idx); Bitmap Index Scan (audit_events_2025_02_action_occurred_at_idx); Bitmap Index Scan (audit_events_2025_03_action_occurred_at_idx); Bitmap Index Scan (audit_events_2025_04_action_occurred_at_idx); Bitmap Index Scan (audit_events_2025_05_action_occurred_at_idx); Bitmap Index Scan (audit_events_2025_06_action_occurred_at_idx); Bitmap Index Scan (audit_events_2025_07_action_occurred_at_idx); Bitmap Index Scan (audit_events_2025_08_action_occurred_at_idx); Bitmap Index Scan (audit_events_2025_09_action_occurred_at_idx); Bitmap Index Scan (audit_events_2025_10_action_occurred_at_idx); Bitmap Index Scan (audit_events_2025_11_action_occurred_at_idx); Bitmap Index Scan (audit_events_2025_12_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_01_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_02_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_03_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_04_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_05_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_06_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_07_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_08_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_09_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_10_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_11_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_12_action_occurred_at_idx); Seq Scan audit_events_* x4 | 29/29 | yes = ref.logins.30d |
| ref.logins.30d | stats_logins_daily 30 days | admin | 236.66 | 164.65 | 187.17 | 210.02 | 124 | 62 | 186.29 | 10043 | Sort > HashedAggregate > Gather > HashedAggregate > Append | Bitmap Heap Scan audit_events_*; Bitmap Index Scan (audit_events_2026_11_action_occurred_at_idx); Seq Scan audit_events_* x5 | 6/29 |  |
| stats_users_by_status | stats_users_by_status | corebench | 215.30 | 72.55 | 100.16 | 149.62 | 200 | 5 | 144.07 | 410 | SortedAggregate | Index Only Scan users (users_status_idx) |  | yes = ref.users_by_status |
| ref.users_by_status | stats_users_by_status | admin | 82.51 | 67.06 | 91.34 | 95.93 | 200 | 5 | 82.11 | 398 | SortedAggregate > Gather Merge > SortedAggregate | Index Only Scan users (users_status_idx) |  |  |
| stats_jobs | stats_jobs | corebench | 634.87 | 259.69 | 471.82 | 739.07 | 67 | 60 | 653.84 | 11405 | Sort > HashedAggregate | Seq Scan jobs |  | yes = ref.jobs |
| ref.jobs | stats_jobs | admin | 229.07 | 187.81 | 215.22 | 237.02 | 109 | 60 | 194.98 | 11407 | SortedAggregate > Gather Merge > Sort > HashedAggregate | Seq Scan jobs |  |  |
| stats_plugins | stats_plugins | corebench | 14.00 | 2.01 | 2.26 | 2.59 | 200 | 5 | 1.32 | 15 | Sort > HashedAggregate | Seq Scan plugins |  | yes = ref.plugins |
| ref.plugins | stats_plugins | admin | 5.42 | 0.66 | 0.94 | 1.23 | 200 | 5 | 0.09 | 1 | Sort > HashedAggregate | Seq Scan plugins |  |  |
| group_member_counts.10_groups | group member counts (10 biggest groups) | corebench | 822.98 | 325.33 | 554.45 | 598.63 | 58 | 10 | 668.92 | 18934 | Sort > HashedAggregate | Seq Scan group_members |  | yes = ref.group_member_counts.10_groups |
| ref.group_member_counts.10_groups | group member counts (10 biggest groups) | admin | 222.53 | 247.09 | 349.85 | 528.75 | 77 | 10 | 282.25 | 18920 | Sort > HashedAggregate > Gather > HashedAggregate | Seq Scan group_members |  |  |
| groups_public.search_prefix | group search prefix | corebench | 132.19 | 76.78 | 127.55 | 139.94 | 200 | 20 | 161.84 | 657 | Limit > Sort | Seq Scan groups |  | yes = ref.groups.search_prefix |
| ref.groups.search_prefix | group search prefix | admin | 230.09 | 60.07 | 82.92 | 112.00 | 200 | 20 | 48.10 | 28055 | Limit > Incremental Sort | Index Scan groups (groups_name_lower_uidx) |  |  |
| stats_audit_range.30d | stats_audit_range 30 days (PR-09) | corebench | 262.95 | 238.49 | 315.91 | 353.69 | 81 | 715 | 363.72 | 14890 | Sort |  |  | yes = ref.audit_range.30d |
| users_search.selective | name search prefix | corebench | 29.71 | 3.19 | 3.76 | 4.61 | 200 | 20 | 3.75 | 22 | Function Scan |  |  | yes = ref.users_search.selective |
| ref.users_search.selective | name search prefix | admin | 13.92 | 1.68 | 2.13 | 2.70 | 200 | 20 | 0.08 | 4 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| ref.audit_range.30d | stats_audit_range 30 days (PR-09) | admin | 559.23 | 321.62 | 444.20 | 517.38 | 60 | 715 | 312.52 | 14856 | Sort > HashedAggregate > Gather > HashedAggregate > Append | Seq Scan audit_events_* x2 | 2/29 |  |
| users_search.low | name search prefix (low selectivity) | corebench | 22.55 | 2.30 | 4.71 | 6.04 | 200 | 20 | 1.73 | 28 | Function Scan |  |  | yes = ref.users_search.low |
| ref.users_search.low | name search prefix (low selectivity) | admin | 379.68 | 212.66 | 314.91 | 450.23 | 87 | 20 | 251.81 | 2478 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| stats_audit_range.30d_by_module | stats_audit_range 30 days (PR-09) | corebench | 352.09 | 240.06 | 365.23 | 376.49 | 78 | 217 | 263.32 | 14890 | Sort > HashedAggregate |  |  |  |
| users_search.empty | name search prefix (empty result) | corebench | 30.59 | 2.11 | 5.83 | 7.04 | 200 | 0 | 1.56 | 42 | Function Scan |  |  | yes = ref.users_search.empty |
| ref.users_search.empty | name search prefix (empty result) | admin | 8.49 | 1.03 | 2.63 | 4.16 | 200 | 0 | 0.08 | 6 | Limit > Sort > BitmapOr | Bitmap Heap Scan users; Bitmap Index Scan (users_name_fold_idx); Bitmap Index Scan (users_name_last_idx) |  |  |
| stats_audit_range.366d | stats_audit_range 366 days (PR-09, the maximum range) | corebench | 2100.52 | 1982.94 | 2329.77 | 2717.19 | 30 | 8461 | 1778.13 | 120415 | Sort |  |  | yes = ref.audit_range.366d |
| users_search.unaccented | name search prefix (unaccented input) | corebench | 27.27 | 1.92 | 4.07 | 5.02 | 200 | 20 | 1.24 | 22 | Function Scan |  |  | yes = ref.users_search.unaccented |
| ref.users_search.unaccented | name search prefix (unaccented input) | admin | 8.21 | 1.36 | 2.60 | 3.54 | 200 | 20 | 0.07 | 4 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| ref.audit_range.366d | stats_audit_range 366 days (PR-09, the maximum range) | admin | 2778.90 | 3475.50 | 4314.27 | 4541.93 | 30 | 8461 | 3815.00 | 120314 | SortedAggregate > Gather Merge > Sort > HashedAggregate > Append | Seq Scan audit_events_* x13 | 13/29 |  |
| users_search.word | name search last-word prefix | corebench | 25.13 | 9.51 | 15.14 | 16.66 | 200 | 20 | 12.65 | 73 | Function Scan |  |  | yes = ref.users_search.word |
| ref.users_search.word | name search last-word prefix | admin | 24.71 | 9.80 | 22.76 | 30.02 | 200 | 20 | 5.20 | 50 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| stats_audit_range.7d | stats_audit_range 7 days (PR-09) | corebench | 157.87 | 131.36 | 235.11 | 295.15 | 133 | 174 | 183.81 | 5439 | Sort |  |  | yes = ref.audit_range.7d |
| stats_audit_range.90d | stats_audit_range 90 days (PR-09) | corebench | 702.87 | 750.14 | 979.77 | 1015.25 | 30 | 2095 | 724.51 | 34114 | Sort |  |  | yes = ref.audit_range.90d |
| ref.audit_range.7d | stats_audit_range 7 days (PR-09) | admin | 257.38 | 200.92 | 231.93 | 246.20 | 101 | 174 | 218.87 | 5414 | Sort > HashedAggregate > Gather > HashedAggregate > Append | Seq Scan audit_events_* | 1/29 |  |
| ref.audit_range.90d | stats_audit_range 90 days (PR-09) | admin | 1258.54 | 1008.20 | 1221.61 | 1227.87 | 30 | 2095 | 946.86 | 34062 | Sort > HashedAggregate > Gather > HashedAggregate > Append | Seq Scan audit_events_* x4 | 4/29 |  |
| stats_logins_range.30d | stats_logins_range 30 days (PR-09) | corebench | 261.03 | 242.95 | 285.49 | 315.96 | 84 | 62 | 276.35 | 14887 | Sort |  |  | yes = ref.logins.30d |
| users_page.first_page | directory keyset pagination | corebench | 28.79 | 2.94 | 4.67 | 6.26 | 200 | 50 | 1.58 | 20 | Function Scan |  |  | yes = ref.users_page.first_page |
| ref.users_page.first_page | directory keyset pagination | admin | 16.75 | 0.87 | 2.27 | 4.51 | 200 | 50 | 0.11 | 4 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| users_page.keyset_mid | directory keyset pagination | corebench | 22.38 | 3.04 | 5.31 | 6.75 | 200 | 50 | 1.89 | 21 | Function Scan |  |  | yes = ref.users_page.keyset_mid |
| ref.users_page.keyset_mid | directory keyset pagination | admin | 12.01 | 1.06 | 2.02 | 3.55 | 200 | 50 | 0.19 | 5 | Limit | Index Only Scan users (users_name_fold_idx) |  |  |
| stats_logins_range.7d | stats_logins_range 7 days (PR-09) | corebench | 123.90 | 47.47 | 71.21 | 95.37 | 200 | 16 | 67.13 | 2589 | Sort |  |  | yes = ref.logins.7d |
| stats_logins_range.90d | stats_logins_range 90 days (PR-09) | corebench | 483.05 | 407.39 | 565.30 | 603.86 | 49 | 182 | 302.83 | 28943 | Sort |  |  | yes = ref.logins.90d |
| ref.logins.7d | stats_logins_daily 7 days | admin | 92.29 | 39.16 | 65.92 | 74.28 | 200 | 16 | 81.51 | 2567 | Sort > HashedAggregate > Append | Bitmap Heap Scan audit_events_*; Bitmap Index Scan (audit_events_2026_12_action_occurred_at_idx); Seq Scan audit_events_* x4 | 5/29 |  |
| ref.logins.90d | stats_logins_daily 90 days | admin | 398.27 | 497.44 | 578.81 | 590.75 | 41 | 182 | 506.34 | 28897 | Sort > HashedAggregate > Gather > HashedAggregate > Append | Bitmap Heap Scan audit_events_*; Bitmap Index Scan (audit_events_2026_09_action_occurred_at_idx); Seq Scan audit_events_* x7 | 8/29 |  |
| groups_search.prefix | group search prefix | corebench | 278.56 | 24.03 | 30.46 | 45.94 | 200 | 20 | 12.59 | 763 | Function Scan |  |  | yes = ref.groups_search.prefix |
| ref.groups_search.prefix | group search prefix | admin | 33.39 | 24.94 | 31.20 | 46.29 | 200 | 20 | 24.41 | 747 | Limit | Index Only Scan groups (groups_name_fold_idx) |  |  |
| groups_page.first_page | group pagination | corebench | 16.96 | 3.17 | 4.22 | 5.38 | 200 | 100 | 1.96 | 19 | Function Scan |  |  | yes = ref.groups_page.first_page |
| ref.groups_page.first_page | group pagination | admin | 8.39 | 1.02 | 1.55 | 2.25 | 200 | 100 | 0.12 | 5 | Limit | Index Only Scan groups (groups_name_fold_idx) |  |  |
| group_members_page.huge_group | group members page | corebench | 29.75 | 3.19 | 4.12 | 4.54 | 200 | 200 | 2.11 | 241 | Function Scan |  |  | yes = ref.group_members.huge_group_page |
| group_members_page.small_group | group members page | corebench | 20.57 | 2.25 | 3.08 | 3.73 | 200 | 4 | 1.45 | 18 | Function Scan |  |  | yes = ref.group_members.small_group_page |
| ref.group_members.small_group_page | group members page | admin | 7.87 | 0.94 | 1.29 | 1.56 | 200 | 4 | 0.37 | 4 | Limit > Sort | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_pkey) |  |  |
| group_members_page.huge_group_with_names | group members page (with names, two-step) | corebench | 38.21 | 10.31 | 13.48 | 14.62 | 200 | 200 | 4.77 | 1052 | Function Scan ; Subquery Scan | Bitmap Heap Scan users; Bitmap Index Scan (users_pkey) |  |  |
| user_groups_page.many_groups | groups of a user | corebench | 17.79 | 2.76 | 3.70 | 4.65 | 200 | 15 | 1.94 | 33 | Function Scan |  |  | yes = ref.user_groups_page.many_groups |
| ref.user_groups_page.many_groups | groups of a user | admin | 7.64 | 0.94 | 1.95 | 2.58 | 200 | 15 | 0.14 | 19 | Limit > Sort | Bitmap Heap Scan group_members; Bitmap Index Scan (group_members_user_idx) |  |  |
| group_has_member.huge_group | membership check | corebench | 16.55 | 2.44 | 3.60 | 4.27 | 200 | 1 | 1.34 | 18 | Result |  |  | yes = ref.group_has_member.huge_group |
| ref.group_has_member.huge_group | membership check | admin | 7.16 | 0.69 | 0.90 | 1.25 | 200 | 1 | 0.07 | 4 | Result | Index Scan group_members (group_members_pkey) |  |  |
| users_search.selective.default_planner | name search prefix (default planner) | corebench | 23.97 | 3.22 | 4.53 | 5.06 | 200 | 20 | 2.25 | 20 | Function Scan |  |  | yes = ref.users_search.selective |
| users_search.low.default_planner | name search prefix low selectivity (default planner) | corebench | 26.63 | 3.94 | 5.52 | 5.83 | 200 | 20 | 3.31 | 26 | Function Scan |  |  | yes = ref.users_search.low |
| users_search.empty.default_planner | name search prefix empty (default planner) | corebench | 21.91 | 3.72 | 5.22 | 6.18 | 200 | 0 | 2.91 | 40 | Function Scan |  |  | yes = ref.users_search.empty |
| users_search.unaccented.default_planner | name search unaccented (default planner) | corebench | 18.70 | 3.21 | 4.09 | 5.32 | 200 | 20 | 2.28 | 20 | Function Scan |  |  | yes = ref.users_search.unaccented |
| users_search.word.default_planner | name search last word (default planner) | corebench | 36.92 | 14.29 | 24.88 | 26.00 | 200 | 20 | 14.75 | 71 | Function Scan |  |  | yes = ref.users_search.word |
| groups_search.prefix.default_planner | group search prefix (default planner) | corebench | 65.96 | 20.49 | 27.36 | 37.43 | 200 | 20 | 23.95 | 761 | Function Scan |  |  | yes = ref.groups_search.prefix |

## Concurrency (one plugin pool of the quota size, latency includes waiting for a connection)

| query | role | pool | workers | seconds | ops | qps | p50 | p95 | p99 | errors |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| users_public.lookup_by_id | inventory | 4 | 4 | 10.0 | 18898 | 1889.2 | 2.01 | 3.00 | 3.89 | 0 |
| users_public.lookup_by_id | inventory | 4 | 8 | 10.0 | 17844 | 1783.5 | 4.33 | 5.92 | 7.16 | 0 |
| users_public.lookup_by_id | inventory | 4 | 16 | 10.0 | 18741 | 1872.4 | 8.37 | 10.60 | 12.03 | 0 |
| users_public.batch_any_100 | inventory | 4 | 4 | 10.0 | 8380 | 837.6 | 4.56 | 7.18 | 8.91 | 0 |
| users_public.batch_any_100 | inventory | 4 | 8 | 10.0 | 8259 | 825.1 | 9.42 | 12.76 | 15.07 | 0 |
| users_public.batch_any_100 | inventory | 4 | 16 | 10.0 | 8701 | 868.0 | 18.14 | 22.50 | 25.40 | 0 |
| users_public.search_prefix_selective | inventory | 4 | 4 | 10.4 | 61 | 5.8 | 574.73 | 1197.27 | 1420.13 | 0 |
| users_public.search_prefix_selective | inventory | 4 | 8 | 11.3 | 64 | 5.6 | 1313.41 | 1748.50 | 2146.50 | 0 |
| users_public.search_prefix_selective | inventory | 4 | 16 | 12.3 | 71 | 5.8 | 2667.12 | 3187.04 | 3308.22 | 0 |
| inventory.join_users_public_50 | inventory | 4 | 4 | 14.0 | 10 | 0.7 | 3905.98 | 6279.58 | 6279.58 | 0 |
| inventory.join_users_public_50 | inventory | 4 | 8 | 18.4 | 15 | 0.8 | 8195.90 | 10125.44 | 10125.44 | 0 |
| inventory.join_users_public_50 | inventory | 4 | 16 | 28.8 | 23 | 0.8 | 15417.35 | 20473.17 | 20667.46 | 0 |
| inventory.two_step_ids_then_any_50 | inventory | 4 | 4 | 10.0 | 7296 | 729.3 | 5.19 | 7.76 | 10.17 | 0 |
| inventory.two_step_ids_then_any_50 | inventory | 4 | 8 | 10.0 | 8605 | 859.9 | 8.88 | 13.46 | 17.78 | 0 |
| inventory.two_step_ids_then_any_50 | inventory | 4 | 16 | 10.0 | 7695 | 768.2 | 20.43 | 28.47 | 34.32 | 0 |
| stats_audit_range.30d | corebench | 4 | 4 | 10.1 | 155 | 15.3 | 246.04 | 385.78 | 443.88 | 0 |
| stats_audit_range.30d | corebench | 4 | 8 | 10.6 | 166 | 15.6 | 471.75 | 671.36 | 807.58 | 0 |
| stats_audit_range.30d | corebench | 4 | 16 | 11.0 | 164 | 14.9 | 1039.16 | 1299.72 | 1467.25 | 0 |
| users_search.selective | corebench | 4 | 4 | 10.0 | 12186 | 1218.3 | 3.13 | 4.54 | 5.55 | 0 |
| users_search.selective | corebench | 4 | 8 | 10.0 | 12608 | 1259.8 | 6.21 | 8.67 | 10.25 | 0 |
| users_search.selective | corebench | 4 | 16 | 10.0 | 11362 | 1134.7 | 13.84 | 17.30 | 19.44 | 0 |
| stats_audit_range.7d | corebench | 4 | 4 | 10.1 | 263 | 26.0 | 138.69 | 229.68 | 290.96 | 0 |
| stats_audit_range.7d | corebench | 4 | 8 | 10.2 | 300 | 29.4 | 259.85 | 379.18 | 459.91 | 0 |
| stats_audit_range.7d | corebench | 4 | 16 | 10.5 | 306 | 29.2 | 537.17 | 706.90 | 783.36 | 0 |
| users_page.first_page | corebench | 4 | 4 | 10.0 | 14332 | 1432.9 | 2.64 | 3.99 | 5.05 | 0 |
| users_page.first_page | corebench | 4 | 8 | 10.0 | 13356 | 1334.8 | 5.88 | 8.14 | 9.51 | 0 |
| users_page.first_page | corebench | 4 | 16 | 10.0 | 13415 | 1339.6 | 11.66 | 15.16 | 18.74 | 0 |
| group_members_page.huge_group | corebench | 4 | 4 | 10.0 | 12064 | 1205.9 | 3.19 | 4.78 | 5.89 | 0 |
| group_members_page.huge_group | corebench | 4 | 8 | 10.0 | 11321 | 1131.4 | 6.87 | 9.27 | 10.93 | 0 |
| group_members_page.huge_group | corebench | 4 | 16 | 10.0 | 11360 | 1134.3 | 13.88 | 17.46 | 20.15 | 0 |
| users_search.selective.default_planner | corebench | 4 | 4 | 10.0 | 12269 | 1226.4 | 3.10 | 4.42 | 5.48 | 0 |
| users_search.selective.default_planner | corebench | 4 | 8 | 10.0 | 11624 | 1161.6 | 6.66 | 9.18 | 11.01 | 0 |
| users_search.selective.default_planner | corebench | 4 | 16 | 10.0 | 11686 | 1167.0 | 13.45 | 16.73 | 18.74 | 0 |
| users_search.low.default_planner | corebench | 4 | 4 | 10.0 | 10283 | 1027.9 | 3.74 | 5.40 | 6.38 | 0 |
| users_search.low.default_planner | corebench | 4 | 8 | 10.0 | 9414 | 940.8 | 8.28 | 11.01 | 12.56 | 0 |
| users_search.low.default_planner | corebench | 4 | 16 | 10.0 | 9383 | 937.1 | 16.88 | 20.75 | 24.30 | 0 |
| users_search.empty.default_planner | corebench | 4 | 4 | 10.0 | 10634 | 1063.0 | 3.62 | 5.20 | 6.17 | 0 |
| users_search.empty.default_planner | corebench | 4 | 8 | 10.0 | 9765 | 975.9 | 7.93 | 11.03 | 13.49 | 0 |
| users_search.empty.default_planner | corebench | 4 | 16 | 10.0 | 9963 | 994.5 | 15.81 | 19.88 | 22.46 | 0 |
| users_search.word.default_planner | corebench | 4 | 4 | 10.0 | 3071 | 306.7 | 13.10 | 19.25 | 24.31 | 0 |
| users_search.word.default_planner | corebench | 4 | 8 | 10.0 | 3174 | 316.5 | 26.02 | 32.76 | 39.85 | 0 |
| users_search.word.default_planner | corebench | 4 | 16 | 10.0 | 2962 | 294.9 | 54.78 | 65.90 | 74.87 | 0 |
| groups_search.prefix.default_planner | corebench | 4 | 4 | 10.0 | 1895 | 189.0 | 22.34 | 29.42 | 42.52 | 0 |
| groups_search.prefix.default_planner | corebench | 4 | 8 | 10.0 | 1882 | 187.6 | 43.07 | 55.91 | 69.99 | 0 |
| groups_search.prefix.default_planner | corebench | 4 | 16 | 10.1 | 1772 | 175.9 | 91.17 | 108.93 | 124.08 | 0 |
