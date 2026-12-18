# Large benchmark (PR-14D), summary

Dataset: users 500,000; groups 50,000; memberships 2,000,000; plugin records (`inventory.resources`) 5,000,000; audit events 10,000,000 (24 monthly partitions); jobs 500,000. Seeded in 70 min (`env.txt`); database sizes in `summary.md`. Raw: `summary.md` (every query, plans, partitions), `results.json`, `explain/`, `write_impact.txt`. Latency: client wall time (ms), warm; buffers: shared hit+read of the EXPLAIN run (outer statement: a Function Scan hides the inner plan). Budgets: plan v2 section 8.1 (p95) and decision B3 for stats. Conditions: shared host, PostgreSQL 16.15 defaults (shared_buffers 128 MB), `-stmt-timeout 120s` (the role guard of 10 s is lifted to see real times). Every compared pair returned the same business result; no query errored.

## Budgets (p95)

| need | query | p50 | p95 | p99 | buffers | budget p95 | result |
|---|---|---:|---:|---:|---:|---:|---|
| lookup user | `users_public.lookup_by_id` | 2.0 | 2.8 | 3.6 | 18 | 5 | PASS |
| lookup missing id | `users_public.lookup_missing` | 2.2 | 2.9 | 3.4 | 17 | 5 | PASS |
| batch 100 | `users_public.batch_any_100` | 4.0 | 5.7 | 7.0 | 414 | 10 | PASS |
| user search selective | `users_search.selective` | 3.2 | 3.8 | 4.6 | 22 | 15 | PASS |
| user search low selectivity | `users_search.low` | 2.3 | 4.7 | 6.0 | 28 | 15 | PASS |
| user search no match | `users_search.empty` | 2.1 | 5.8 | 7.0 | 42 | 15 | PASS |
| user search unaccented | `users_search.unaccented` | 1.9 | 4.1 | 5.0 | 22 | 15 | PASS |
| user search last word | `users_search.word` | 9.5 | 15.1 | 16.7 | 73 | 15 | FAIL |
| group search | `groups_search.prefix` | 24.0 | 30.5 | 45.9 | 763 | 15 | FAIL |
| directory page first | `users_page.first_page` | 2.9 | 4.7 | 6.3 | 20 | 15 | PASS |
| directory page mid | `users_page.keyset_mid` | 3.0 | 5.3 | 6.7 | 21 | 15 | PASS |
| group list page | `groups_page.first_page` | 3.2 | 4.2 | 5.4 | 19 | 15 | PASS |
| members page huge group | `group_members_page.huge_group` | 3.2 | 4.1 | 4.5 | 241 | 20 | PASS |
| members page + names | `group_members_page.huge_group_with_names` | 10.3 | 13.5 | 14.6 | 811 | 20 | PASS |
| members page small | `group_members_page.small_group` | 2.3 | 3.1 | 3.7 | 18 | 20 | PASS |
| user's groups page | `user_groups_page.many_groups` | 2.8 | 3.7 | 4.7 | 33 | 20 | PASS |
| 50 records + owner, JOIN on view | `inventory.join_users_public_50` | 4507.4 | 5220.6 | 5764.4 | 9644 | 20 | FAIL |
| 50 records + owner, two-step | `inventory.two_step_ids_then_any_50` | 4.7 | 7.4 | 8.9 | 212 | 20 | PASS |
| audit 7 d | `stats_audit_range.7d` | 131.4 | 235.1 | 295.2 | 5439 | 150 | FAIL |
| audit 30 d | `stats_audit_range.30d` | 238.5 | 315.9 | 353.7 | 14890 | 300 | FAIL |
| audit 90 d | `stats_audit_range.90d` | 750.1 | 979.8 | 1015.2 | 34114 | 800 | FAIL |
| audit 366 d | `stats_audit_range.366d` | 1982.9 | 2329.8 | 2717.2 | 120415 | 2500 | PASS |
| logins 7 d | `stats_logins_range.7d` | 47.5 | 71.2 | 95.4 | 2589 | 150 | PASS |
| logins 30 d | `stats_logins_range.30d` | 243.0 | 285.5 | 316.0 | 14887 | 300 | PASS |
| logins 90 d | `stats_logins_range.90d` | 407.4 | 565.3 | 603.9 | 28943 | 800 | PASS |
| (old view) audit 30 d daily | `stats_audit_daily.30d_by_module` | 7189.7 | 9038.2 | 9505.6 | 229882 | 300 | FAIL |
| (old view) logins 30 d | `stats_logins_daily.30d` | 4468.7 | 5372.4 | 5593.4 | 259817 | 300 | FAIL |

`inventory.join_users_public_50` is the JOIN on the `users_public` view (not flattened; 4.5 s p50 at Large, 227 ms at Standard): use the two-step form or a core_api function (PR-15B input). Old-view rows are for comparison only.

## Planner settings: function-level `enable_seqscan/enable_bitmapscan = off` vs default planner (bench copies, same bodies)

| search | forced p50 / p95 / p99 | default p50 / p95 / p99 | buffers forced / default |
|---|---|---|---|
| selective | 3.2 / 3.8 / 4.6 | 3.2 / 4.5 / 5.1 | 22 / 20 |
| low selectivity | 2.3 / 4.7 / 6.0 | 3.9 / 5.5 / 5.8 | 28 / 26 |
| no match | 2.1 / 5.8 / 7.0 | 3.7 / 5.2 / 6.2 | 42 / 40 |
| unaccented | 1.9 / 4.1 / 5.0 | 3.2 / 4.1 / 5.3 | 22 / 20 |
| last word | 9.5 / 15.1 / 16.7 | 14.3 / 24.9 / 26.0 | 73 / 71 |
| groups | 24.0 / 30.5 / 45.9 | 20.5 / 27.4 / 37.4 | 763 / 761 |

Reading: at Large the default planner gives the same latency and similar buffers for these functions (inner plans were not captured for the default copies), so the hints give nothing measurable for selective, low, empty and unaccented searches (differences of 0-2 ms); they only help the last-word search (p95 15.1 vs 24.9 ms; the default exceeds the 15 ms budget). The planner debt is therefore small today but not zero; keep the hint scoped to the function and re-check on a new PostgreSQL major.

## Concurrency (one pool of 4, 10 s per level; workers 4 / 8 / 16)

| query | workers | q/s | p50 | p95 | p99 | errors |
|---|---:|---:|---:|---:|---:|---:|
| `users_public.lookup_by_id` | 4 | 1889 | 2.0 | 3.0 | 3.9 | 0 |
| `users_public.lookup_by_id` | 8 | 1784 | 4.3 | 5.9 | 7.2 | 0 |
| `users_public.lookup_by_id` | 16 | 1872 | 8.4 | 10.6 | 12.0 | 0 |
| `users_public.batch_any_100` | 4 | 838 | 4.6 | 7.2 | 8.9 | 0 |
| `users_public.batch_any_100` | 8 | 825 | 9.4 | 12.8 | 15.1 | 0 |
| `users_public.batch_any_100` | 16 | 868 | 18.1 | 22.5 | 25.4 | 0 |
| `users_public.search_prefix_selective` | 4 | 6 | 574.7 | 1197.3 | 1420.1 | 0 |
| `users_public.search_prefix_selective` | 8 | 6 | 1313.4 | 1748.5 | 2146.5 | 0 |
| `users_public.search_prefix_selective` | 16 | 6 | 2667.1 | 3187.0 | 3308.2 | 0 |
| `inventory.join_users_public_50` | 4 | 1 | 3906.0 | 6279.6 | 6279.6 | 0 |
| `inventory.join_users_public_50` | 8 | 1 | 8195.9 | 10125.4 | 10125.4 | 0 |
| `inventory.join_users_public_50` | 16 | 1 | 15417.4 | 20473.2 | 20667.5 | 0 |
| `inventory.two_step_ids_then_any_50` | 4 | 729 | 5.2 | 7.8 | 10.2 | 0 |
| `inventory.two_step_ids_then_any_50` | 8 | 860 | 8.9 | 13.5 | 17.8 | 0 |
| `inventory.two_step_ids_then_any_50` | 16 | 768 | 20.4 | 28.5 | 34.3 | 0 |
| `stats_audit_range.30d` | 4 | 15 | 246.0 | 385.8 | 443.9 | 0 |
| `stats_audit_range.30d` | 8 | 16 | 471.7 | 671.4 | 807.6 | 0 |
| `stats_audit_range.30d` | 16 | 15 | 1039.2 | 1299.7 | 1467.3 | 0 |
| `users_search.selective` | 4 | 1218 | 3.1 | 4.5 | 5.6 | 0 |
| `users_search.selective` | 8 | 1260 | 6.2 | 8.7 | 10.2 | 0 |
| `users_search.selective` | 16 | 1135 | 13.8 | 17.3 | 19.4 | 0 |
| `stats_audit_range.7d` | 4 | 26 | 138.7 | 229.7 | 291.0 | 0 |
| `stats_audit_range.7d` | 8 | 29 | 259.8 | 379.2 | 459.9 | 0 |
| `stats_audit_range.7d` | 16 | 29 | 537.2 | 706.9 | 783.4 | 0 |
| `users_page.first_page` | 4 | 1433 | 2.6 | 4.0 | 5.1 | 0 |
| `users_page.first_page` | 8 | 1335 | 5.9 | 8.1 | 9.5 | 0 |
| `users_page.first_page` | 16 | 1340 | 11.7 | 15.2 | 18.7 | 0 |
| `group_members_page.huge_group` | 4 | 1206 | 3.2 | 4.8 | 5.9 | 0 |
| `group_members_page.huge_group` | 8 | 1131 | 6.9 | 9.3 | 10.9 | 0 |
| `group_members_page.huge_group` | 16 | 1134 | 13.9 | 17.5 | 20.1 | 0 |
| `users_search.selective.default_planner` | 4 | 1226 | 3.1 | 4.4 | 5.5 | 0 |
| `users_search.selective.default_planner` | 8 | 1162 | 6.7 | 9.2 | 11.0 | 0 |
| `users_search.selective.default_planner` | 16 | 1167 | 13.4 | 16.7 | 18.7 | 0 |
| `users_search.low.default_planner` | 4 | 1028 | 3.7 | 5.4 | 6.4 | 0 |
| `users_search.low.default_planner` | 8 | 941 | 8.3 | 11.0 | 12.6 | 0 |
| `users_search.low.default_planner` | 16 | 937 | 16.9 | 20.8 | 24.3 | 0 |
| `users_search.empty.default_planner` | 4 | 1063 | 3.6 | 5.2 | 6.2 | 0 |
| `users_search.empty.default_planner` | 8 | 976 | 7.9 | 11.0 | 13.5 | 0 |
| `users_search.empty.default_planner` | 16 | 994 | 15.8 | 19.9 | 22.5 | 0 |
| `users_search.word.default_planner` | 4 | 307 | 13.1 | 19.2 | 24.3 | 0 |
| `users_search.word.default_planner` | 8 | 316 | 26.0 | 32.8 | 39.9 | 0 |
| `users_search.word.default_planner` | 16 | 295 | 54.8 | 65.9 | 74.9 | 0 |
| `groups_search.prefix.default_planner` | 4 | 189 | 22.3 | 29.4 | 42.5 | 0 |
| `groups_search.prefix.default_planner` | 8 | 188 | 43.1 | 55.9 | 70.0 | 0 |
| `groups_search.prefix.default_planner` | 16 | 176 | 91.2 | 108.9 | 124.1 | 0 |

Throughput stays flat from 4 to 16 workers and latency grows in proportion (queueing on the pool, no errors, no timeouts): the pool of 4 is the limit, not PostgreSQL. Heavy queries (stats 7/30 d, JOIN page) hold a connection for 0.1-5 s, so a few of them starve a pool of 4.

## Write impact (`write_impact.txt`, 20,000 rows per step, 3 rounds, single session, rolled back)

db=wk_bench_large heap=75 MB users_name_fold_idx=56 MB users_name_last_idx=60 MB all_indexes=435 MB

round 1 with : insert 20000 rows 7806 ms (390 us/row) | rename 20000 rows 13660 ms (683 us/row, hot 0/20000) | status 20000 rows 9783 ms (489 us/row, hot 0/20000)

round 1 without : insert 20000 rows 4208 ms (210 us/row) | rename 20000 rows 6778 ms (339 us/row, hot 0/20000) | status 20000 rows 5826 ms (291 us/row, hot 0/20000)

round 2 with : insert 20000 rows 4784 ms (239 us/row) | rename 20000 rows 7090 ms (355 us/row, hot 0/20000) | status 20000 rows 11553 ms (578 us/row, hot 0/20000)

round 2 without : insert 20000 rows 4179 ms (209 us/row) | rename 20000 rows 7281 ms (364 us/row, hot 0/20000) | status 20000 rows 5570 ms (278 us/row, hot 0/20000)

round 3 with : insert 20000 rows 5838 ms (292 us/row) | rename 20000 rows 6740 ms (337 us/row, hot 0/20000) | status 20000 rows 7422 ms (371 us/row, hot 0/20000)

round 3 without : insert 20000 rows 4369 ms (218 us/row) | rename 20000 rows 7720 ms (386 us/row, hot 0/20000) | status 20000 rows 4788 ms (239 us/row, hot 0/20000)

Mean us/row over 3 rounds (insert / rename / status change): with the two name indexes [307, 458, 479], without [212, 363, 269]. No update was HOT in either mode (other indexes cover `status`/`updated_at` columns), so the name indexes add index-entry cost, not lost HOT.

## Index sizes

users: heap 75 MB; `users_name_fold_idx` 64 MB; `users_name_last_idx` 68 MB; `users_pkey` 20 MB; all indexes 435-523 MB (summary: core.users 510 MB total). `groups_name_fold_idx` 7.9 MB; `group_members_pkey` 126 MB. Total with indexes (MB): audit_events 5398, inventory.resources 2563, group_members 311, jobs 259, users 510.

## EXPLAIN excerpts (inner plans)

`stats_audit_range` 7 d (the same SQL as the function; the function itself shows only a Sort/Function Scan): partition pruning works (`Subplans Removed: 28`, one monthly partition), but inside it a Parallel Seq Scan of `audit_events_2026_12` reads 5,414 buffers and discards 45,627 rows per worker; 213 ms execution, plus 71 ms planning (5,439 buffers of catalog for 29 partitions). The partitions have `(action, occurred_at)` indexes only, so a time-range without an action filter cannot use an index. 30 d: 14.9k buffers; 90 d: 34k; 366 d: 120k. Cost is linear in the partitions touched, not in the window.

`groups_search` `Phong Ha`: the plan is an Index Only Scan on `groups_name_fold_idx` (5 buffers, 0.7 ms) for the prefix branch; the function takes 24 ms p50 / 761 buffers because of the word-prefix branch (no index serves a word that is not the first).

## Failures and notes

- FAIL: stats 7 d (p95 235 vs 150), 30 d (316 vs 300), 90 d (980 vs 800); PASS: 366 d (2330 vs 2500), logins 30 d 286 vs 300, 7 d, 90 d (565 vs 800).
- FAIL: group search (30.5 vs 15; word-prefix branch), user search last word (15.1 vs 15, marginal). Search by prefix and directory/membership pages pass with a wide margin.
- Parallel vacuum failed with the container's 64 MB /dev/shm; `VACUUM (ANALYZE, PARALLEL 0)` was run by hand. Parallel queries ran normally.
- p95 on a shared host varies about 30%; plans and buffers are the stable part.
