# PR-15B: middle-word search (B1) and audit statistics budget (B3)

Dataset `largelite` (`env.txt`): 500,000 users, 50,000 groups, 10,000,000 audit events in 29 partitions; PostgreSQL 16.15
defaults; plugin role `webkit_plugin_corebench`; client wall time in ms, warm, p95 unless said. Every compared query
returned the same business result as its `ref.*` twin on the base tables (0 mismatches). The host was shared and loaded
(`env.txt`): compare the pairs, not the absolute values with `baselines/large/`.

## B3: `stats_audit_range` (index `audit_events_range_idx` + function-level planner settings, migration 202612281310)

| range | budget | before p50 / p95 | after p50 / p95 |
|---|---:|---:|---:|
| 7 d | 150 | 107 / 209 | 67 / 89 |
| 30 d | 300 | 336 / 390 | 252 / 278 |
| 30 d by module | - | 322 / 374 | 227 / 281 |
| 90 d | 800 | 676 / 813 | 504 / 560 |
| 366 d | 2,500 | 2,138 / 2,531 | 1,693 / 2,437 |

Why: the query needs `occurred_at`, `module`, `action`, `result`; no partition index held all four, so every overlapping
partition was a heap scan (640 bytes and 13 rows a page; the first and last partition in full). The covering index
(`(occurred_at) INCLUDE (module, action, result)`, 13 MB a partition, 547 MB in all = 10% of the 5.4 GB of table and
indexes) is 3 times narrower. The default costs still prefer the heap scan for a partition that the range covers mostly,
and a single-range index-only scan is not parallel, so the function sets `parallel_setup_cost = 0, parallel_tuple_cost = 0,
min_parallel_index_scan_size = 0, random_page_cost = 1.1` (function-level `SET`, same class as users_search's). Measured
with plain statements, 3 runs each, interleaved (host loaded): heap scan vs index-only with those settings: 7 d 190 vs 110
ms, 30 d 390 vs 260, 90 d 850-1000 vs 500-700, 366 d 2,700-3,300 vs 2,000-2,600. Index-only without the parallel settings
was worse for 30+ days (single worker). A day-expression index `((occurred_at AT TIME ZONE 'UTC')::date, module, action,
result)` was not better (the planner kept the hash aggregate; 40 s build). Planning time: 70 ms in a fresh session
(relcache of 29 partitions x 10 indexes), 5-8 ms in a warm one (the bench pool); not changed by the index.
Write cost, 200,000 audit inserts, 3 interleaved rounds: with the index 37-62 us a row, without 38-54: no measurable
difference (`write_impact_audit.txt`). Build: 21 s for 10,000,000 events, under a SHARE lock of the partitions (recipe for
a lock-free build in the migration header). 366 d passes with little margin (2,437 of 2,500 under a load average of 47).

## B1: middle-word search

Candidates, 500,000 users (measured on a loaded host, `EXPLAIN ANALYZE`, ordered by folded name, limit 20):

| candidate | build / size | rare-ish term (4,619 trigram candidates, 0 real) | two common words (`van an`) | write cost (20,000 inserts / renames, us a row) |
|---|---|---:|---:|---|
| FTS GIN (`to_tsvector('simple', fold(name))`, `van:* <-> an:*`) | 6.4 s / 3.1 MB | in-order walk 1,551 ms (463k entries filtered) | 159 ms (4,158 candidates rechecked) | insert 241-311, rename 297-544 (baseline 250-467 / 505-774: noise) |
| pg_trgm GIN on the folded name (`LIKE '% van an%'`) | 7.8 s / 11 MB | 123 ms (heap recheck of 4,619 rows, 27 us a row) | 4.7 ms (planner walks the name index) | insert 209-348, rename 300-420 (same noise) |
| word-suffix table + in-order walk (chosen) | 0.4 s index + backfill / 182 MB (-60 MB: `users_name_last_idx` dropped) | 5 ms | 16 ms p95 (first 20 of 3% of the rows, walk) | insert +240, rename +230 (trigger, 2-3 rows and 2 index entries per name): 260 -> 490 and 375 -> 600 |

Both GIN candidates are an order of magnitude smaller and cheaper to write, but a trigram or tsvector match is a heap
recheck that recomputes the folded name (7-27 us a row), so a term with a few thousand candidates costs 100+ ms, and for
a common term the planner has no way to know that walking the name index in order is cheaper. The word-suffix table is
exact (no recheck) and ordered by suffix; the function chooses between it and an in-order walk by counting the term's
index entries first (migration header). `ILIKE '%x%'` was not tried (full scan, 3 s at this size).

| need | before p95 | after p95 | budget |
|---|---:|---:|---:|
| user search selective / low / empty / unaccented | 4.2 / 4.2 / 4.0 / 3.3 | 6.5 / 6.1 / 6.3 / 5.8 | 15 |
| user search last word (`Hương`) | 15.2 | 10.2 | 15 |
| group search prefix (`Phòng Hà`) | 26.0 | 7.3 | 15 |
| middle word in 40 / 400 / 1,500 / 4,000 names | not found | 5.3 / 8.9 / 8.9 / 7.5 | 15 |
| middle word, common (`Văn`, 17% of names) | not found | 12.5 | 15 |
| two consecutive common words (`Văn An`) | not found | 16.4 | 15 (miss) |
| one letter (`a`) | not found | 10.9 | 15 |
| group middle word in 30 / 600 / common | not found | 4.4 / 9.7 / 9.2 | 15 |

The prefix searches pay about 2 ms for the probe (count of the term's word entries) that every search now runs.
Known weak spot: a common term whose matches are bunched late in the name order (a first word that is also a middle word
elsewhere: group `Nha`) can exceed the walk bound and falls back to the word index (25-45 ms for 13,000 matches, seen with a
bound of 5,000 entries before it was widened to 10,000 for groups); the answer is exact, only slower.
