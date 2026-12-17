# core-api-bench results: wk_bench_rep_standard

- Run: 2026-12-17T22:38:57Z to 2026-12-17T22:43:45Z (UTC)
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
| stats_audit_daily.30d_by_module | stats_audit_daily 30 days | corebench | 1075.13 | 646.04 | 996.56 | 1189.15 | 30 | 217 | 564.09 | 22936 | Sort > HashedAggregate > Append | Seq Scan audit_events_* x17 | 17/17 | yes = ref.audit.30d_by_module |
| ref.audit.30d_by_module | stats_audit_daily 30 days | admin | 177.19 | 96.81 | 113.70 | 123.44 | 200 | 217 | 101.25 | 2945 | Sort > HashedAggregate > Gather > HashedAggregate > Append | Seq Scan audit_events_* x6 | 6/17 |  |
| stats_logins_daily.30d | stats_logins_daily 30 days | corebench | 1062.89 | 788.70 | 922.53 | 1119.21 | 30 | 62 | 777.50 | 25996 | Sort > HashedAggregate > Append | Bitmap Heap Scan audit_events_* x13; Bitmap Index Scan (audit_events_2025_12_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_01_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_02_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_03_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_04_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_05_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_06_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_07_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_08_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_09_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_10_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_11_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_12_action_occurred_at_idx); Seq Scan audit_events_* x4 | 17/17 | yes = ref.logins.30d |
| ref.logins.30d | stats_logins_daily 30 days | admin | 83.17 | 49.02 | 62.11 | 86.17 | 200 | 62 | 61.96 | 2204 | Sort > HashedAggregate > Append | Bitmap Heap Scan audit_events_* x2; Bitmap Index Scan (audit_events_2026_11_action_occurred_at_idx); Bitmap Index Scan (audit_events_2026_12_action_occurred_at_idx); Seq Scan audit_events_* x4 | 6/17 |  |
| stats_users_by_status | stats_users_by_status | corebench | 50.18 | 19.05 | 28.64 | 43.45 | 200 | 5 | 22.60 | 58 | SortedAggregate | Index Only Scan users (users_status_idx) |  | yes = ref.users_by_status |
| ref.users_by_status | stats_users_by_status | admin | 35.74 | 15.31 | 18.77 | 26.03 | 200 | 5 | 28.46 | 44 | SortedAggregate | Index Only Scan users (users_status_idx) |  |  |
| stats_jobs | stats_jobs | corebench | 123.77 | 50.68 | 60.08 | 66.32 | 200 | 60 | 42.55 | 1154 | Sort > HashedAggregate | Seq Scan jobs |  | yes = ref.jobs |
| ref.jobs | stats_jobs | admin | 67.06 | 41.71 | 55.28 | 66.85 | 200 | 60 | 31.64 | 1140 | Sort > HashedAggregate | Seq Scan jobs |  |  |
| stats_plugins | stats_plugins | corebench | 8.72 | 1.96 | 2.72 | 3.03 | 200 | 5 | 1.42 | 15 | Sort > HashedAggregate | Seq Scan plugins |  | yes = ref.plugins |
| ref.plugins | stats_plugins | admin | 4.05 | 0.56 | 0.84 | 1.22 | 200 | 5 | 0.08 | 1 | Sort > HashedAggregate | Seq Scan plugins |  |  |
| stats_audit_range.30d | stats_audit_range 30 days (PR-09) | corebench | 196.35 | 96.09 | 181.55 | 196.95 | 175 | 481 | 162.22 | 2979 | Sort |  |  | yes = ref.audit_range.30d |
| ref.audit_range.30d | stats_audit_range 30 days (PR-09) | admin | 178.99 | 117.89 | 144.89 | 161.46 | 175 | 481 | 110.83 | 2945 | Sort > HashedAggregate > Gather > HashedAggregate > Append | Seq Scan audit_events_* x2 | 2/17 |  |
| stats_audit_range.30d_by_module | stats_audit_range 30 days (PR-09) | corebench | 214.33 | 97.10 | 176.10 | 208.80 | 176 | 217 | 156.82 | 2979 | Sort > HashedAggregate |  |  |  |
| stats_audit_range.366d | stats_audit_range 366 days (PR-09, the maximum range) | corebench | 915.04 | 1561.80 | 2115.18 | 2273.45 | 30 | 5699 | 1678.19 | 35211 | Sort |  |  | yes = ref.audit_range.366d |
| ref.audit_range.366d | stats_audit_range 366 days (PR-09, the maximum range) | admin | 1057.38 | 875.97 | 1066.38 | 1112.91 | 30 | 5699 | 763.11 | 22922 | Sort > HashedAggregate > Gather > HashedAggregate > Append | Seq Scan audit_events_* x13 | 13/17 |  |
| stats_logins_range.30d | stats_logins_range 30 days (PR-09) | corebench | 135.93 | 56.10 | 82.40 | 111.47 | 200 | 62 | 72.08 | 2221 | Sort |  |  | yes = ref.logins.30d |
