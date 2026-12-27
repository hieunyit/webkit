# core-api-bench

Reproducible benchmark of the `core_api` read surface (plan v2 §8, PR-02): lookup, batch, search, pagination,
membership, plugin-table JOIN and the statistics views, measured **under real plugin roles** on PostgreSQL 16, with
the base-table reference query next to each view query. It only measures: no view, function, index or migration is
created or changed.

## Run

```sh
tools/core-api-bench/run.sh small            # ~2 min (seed ~40 s)
tools/core-api-bench/run.sh standard --save  # the baseline: ~15 min, writes baselines/standard/
tools/core-api-bench/run.sh standard -- -only 'stats_|ref\.audit' -n 100   # runner flags after --
```

Needs docker and the compose PostgreSQL 16 on `localhost:5432` (`webkit`/`webkit`, a superuser as in
`docker-compose.yml`). The script:

1. builds `cmd/server` and the runner (`go/internal/cmd/corebench`) in `golang:1.27` into `$WK_BENCH_WORK`
   (default `${TMPDIR:-/tmp}/core-api-bench`, never inside the repository);
2. creates `wk_bench_<size>` (refused for any name not starting with `wk_bench_`; the runner checks it again);
3. `server migrate` (all core and plugin migrations; provisions `webkit_plugin_inventory` as in production);
4. `corebench provision`: provisions the bench plugin `corebench` (`webkit_plugin_corebench`) with the real
   `pluginiso.Provision` (every view of `pluginiso.CoreViews` in `core_read`, tier-standard pool 4, the same
   statement/lock/idle guards as inventory), and writes the `core.plugins` rows of `inventory` and `corebench` with
   `approved_capabilities.core_read` = declared, as the server does in `approval_mode: git`, so every view gates rows
   through `core.plugin_may_read` exactly as in production;
5. seeds the size (`fixtures/seed.sql`), then `VACUUM (ANALYZE)`;
6. `corebench run`: for every file of `queries/`, under the file's role, records the cold run, the warm latencies and
   one `EXPLAIN (ANALYZE, BUFFERS, SETTINGS, FORMAT JSON)`, checks the business result against the reference, then
   runs the concurrency check;
7. drops the database and the bench role (`--keep` keeps both for inspection).

Output (`$WK_BENCH_WORK/out/<size>/`, or `baselines/<size>/` with `--save`): `summary.md` (the table),
`results.json` (everything, including environment and settings), `env.txt` (hardware, kernel, docker, git sha),
`explain/<query>.json` (the raw plans; a two-step query has one file per step).

### Large (PR-14D)

`run.sh large --keep -- -stmt-timeout 120s`, then `psql -d wk_bench_large -f fixtures/write_impact.sql` (write impact of the
name-fold indexes: 20,000 inserts / renames / status changes, with and without `users_name_fold_idx` +
`users_name_last_idx`, three rounds, each rolled back). `-stmt-timeout` lifts the plugin roles' 10 s `statement_timeout`
so a slow query shows its real time instead of an error (the role guard stays what production runs with). Queries
`20*` call bench-only copies of `users_search` / `groups_search` without `enable_seqscan` / `enable_bitmapscan` off
(`fixtures/planner_variants.sql`, built from the installed definitions in the bench database only). Results:
`baselines/large/summary.md` (the PR-14D comparison tables are in `baselines/large/report.md`).

### largelite and PR-15B

`run.sh largelite --keep -- -stmt-timeout 120s` seeds Large users (500,000), groups (50,000) and audit events (10,000,000) with
small memberships, plugin records and jobs (about 41 min instead of 70), enough for the search and audit-range queries. The seed
also writes rare middle words (`Aurelian` x40, `Bellamy` x400, `Corvina` x1,500, `Dorrance` x4,000 users; groups x30 / x600) for
the `21*` / `22*` middle-word queries. `fixtures/write_impact_words.sh` and `write_impact_audit.sh` measure write cost.
Results and the candidate comparison: `baselines/search-audit-pr15b/report.md`.

### Budgets and CI (R-09)

`budgets/{small,standard,large}.txt` hold the p95 budget (ms) of each query. `run.sh <size> --check budgets/<size>.txt` runs
`corebench check` after the run (exit 1 on a breach, an error, a result that differs from its reference, or a budget naming a
missing query); `-- -budgets <file>` restricts the run to the budgeted queries and their references (the PR smoke:
`perf-smoke` in `ci.yml`). Nightly Standard: `perf-nightly.yml`; Large before a release: `perf-large.yml` (docs/vi/RELEASING.md).

### Roles

| role in a query file | login | used for |
|---|---|---|
| `inventory` | `webkit_plugin_inventory` (password: the dev derivation of `pluginiso.Password`, or `WEBKIT_PLUGIN_INVENTORY_DB_PASSWORD`) | `users_public` lookups, batch, search; the JOIN of the real plugin table `inventory.resources` |
| `corebench` | `webkit_plugin_corebench` (same derivation) | the views inventory does not declare: `users_directory`, `groups_public`, `group_members_public`, `group_member_counts`, `stats_*` |
| `admin` | the migrate role (`webkit`) | reference queries on the base tables (`core.*`), which no plugin role can read |

The runner logs in with the plugin's own password (no `SET ROLE`), and refuses to run if `session_user` is not the
plugin role. Note that `server migrate` re-applies the attributes of `webkit_plugin_inventory`, a cluster-wide role:
with the dev password derivation it sets the same password every local database uses.

## Datasets (`fixtures/`)

Sizes of plan §8.2 (`fixtures/sizes.sh`):

| | Small | Standard | Large (baselines/large/) |
|---|---:|---:|---:|
| users | 5,000 | 50,000 | 500,000 |
| groups | 500 | 5,000 | 50,000 |
| memberships | 20,000 | 200,000 | 2,000,000 |
| plugin records (`inventory.resources`) | 50,000 | 500,000 | 5,000,000 |
| audit events | 100,000 | 1,000,000 | 10,000,000 |
| audit period (monthly partitions) | 3 months | 12 months | 24 months |
| jobs (not in §8.2) | 5,000 | 50,000 | 500,000 |

Deterministic: every value is a function of the row number (`bench.h(salt, i)`: md5-based, no `random()`), ids are
`md5('wk_bench:<kind>:<i>')::uuid`. Timestamps are relative to the run's day (the views compare with `now()`), so the
same size always has the same rows and the same distribution relative to "today".

Distribution (§8.2):

- names: Vietnamese with surname frequencies (Nguyễn 38%, Trần 11%, Lê 9%, …), weighted middle names, 40 given
  names, hence many duplicates; 7% written without diacritics, 0.5% stored in decomposed Unicode (NFD), 8% English
  names (12 distinct names, heavy duplicates);
- status: 88% active, 3% locked (`locked_at`), 5% disabled, 3% invited, 1% anonymized;
- groups: one group with 10% of all memberships ("Toàn công ty", 21% of the Standard users), nine with 3% each, the
  rest 0.2x to 1.8x of the mean (~25); 8% of the memberships expired (hidden by the views), 4% expire later;
- skewed units: half of the plugin records belong to 1% of the users; customers (`scope_id`) follow ~200·h³ (the first
  customer holds ~20%), 10% have none; 8% of the records archived;
- audit: evenly over the period, in time order, in monthly partitions created for the past months as the partition
  CronJob would have; action mix with ~25% `auth.login`, 3% `auth.login_failed`, 5% `sso.login`; actors skewed;
- jobs: 12 kinds, skewed, 85% succeeded; 12 extra `core.plugins` rows in every state for `stats_plugins`.

`bench.params` holds the bound parameters (one user, 100 users spread over the directory, a missing id, search terms
of high/low/no selectivity, unaccented and substring terms, the huge and a small group, cursors in the middle of the
directory and of the huge group, the user in most groups). `audit_pii` is not seeded (no measured query reads it).

## Query files (`queries/`)

One file per query; headers:

```sql
-- name: users_public.lookup_by_id        unique name
-- class: lookup by id                    query class (the baseline table)
-- role: inventory | corebench | admin
-- params: user_one, ...                  bench.params keys bound as $1.. (uuid / uuid[] / text, as the platform binds)
-- same-as: ref.users.lookup_by_id        compare the business result with this query first
-- compare: ordered | set                 (default ordered)
-- concurrency: yes                       include in the concurrency check
-- note: ...
SELECT ...;
-- @step                                  a second statement (two-step variant)
-- params: @prev.owner_user_id            the distinct uuids of a column of the previous step
-- enrich: owner_user_id=id               result = previous rows + this step's other columns, matched on the key
SELECT ...;
```

Classes: lookup by id (and a missing id), batch 100 `ANY`, name search prefix (selective, low selectivity, empty,
unaccented input), name search contains, directory keyset pagination (first page and a cursor in the middle),
newest-first page, group members page (huge group keyset, small group, huge group sorted by member name), groups of a
user, plugin table JOIN `users_public` LIMIT 50 and the two-step id-then-`ANY` variant, JOIN with a filter on the
owner name, `stats_audit_daily` and `stats_logins_daily` over 30 days, `stats_users_by_status`, `stats_jobs`,
`stats_plugins`, `group_member_counts`, group search prefix. Each view query has a `ref.*` twin on the base tables.

## Method

- **Business result first**: a query with `same-as` must return the same rows (count and hash, ordered or as a set)
  as its reference before its speed means anything; a mismatch fails the run. Windows such as "last 7 days" move at midnight UTC: when a pair
  was measured on two different days, the runner runs it again back to back before comparing.
- **Warm**: 10 untimed runs, then up to `-n` (200) timed runs within `-budget` (20 s) but at least `-min` (30), on one
  connection per role. Latency = client wall time of the whole query (all steps, every row read) over localhost,
  with pgx's default exec mode (`cache_statement`, as the platform): PostgreSQL may switch a prepared statement to a
  generic plan after 5 executions, which the timed runs include and the EXPLAIN (custom plan, bound values) does not.
- **Cold**: the first execution on a new connection: new backend (empty catalog and plan caches), statement not yet
  prepared. Shared buffers and the OS page cache are **not** dropped: the PostgreSQL instance is shared (restarting it
  or evicting buffers is not possible there, and PG 16 has no `pg_buffercache_evict`).
- **EXPLAIN**: one `EXPLAIN (ANALYZE, BUFFERS, SETTINGS, FORMAT JSON)` per step after the warm loop, same role and
  values. The summary keeps execution/planning time, shared buffers, temp blocks, rows removed by filter, the node
  path, every scan (relation, index), sorts (disk or memory) and the number of `audit_events` partitions scanned out
  of the total (pruning). With `--check`, a separate session loads `auto_explain` after timing, switches to the benchmark plugin
  and checks the nested plan of `stats_audit_range` for 30 days. The run requires pruning and fails if any scanned
  monthly partition is outside the query window. A default partition may contain dates without a monthly partition.
  Use a disposable PostgreSQL 16 instance with permission to load this extension. The outer Function Scan cannot establish pruning.
- **Concurrency**: each `concurrency: yes` query for `-conc` (10 s) on one pgxpool of the plugin pool quota (`-pool`,
  4 = tier standard), with 4 workers (pool exactly used), 8 workers (2x) and 16 workers (4x oversubscribed: latency includes waiting
  for a connection). It is one pod's pool, not a multi-pod or HTTP test.
- **Percentiles**: nearest rank over the timed runs; `n` is in the table (p99 of 30 samples is the maximum but one).

## Baselines

`baselines/standard/` is the official baseline of PR-02 (see its `summary.md` and `env.txt`). A new baseline must be
taken on the same kind of host and noted with its conditions; compare plans (scans, pruning, disk sorts, buffers)
before milliseconds — plan v2 §11.2 forbids pinning exact JSON plans.

### Standard baseline, 2026-12-17 (`baselines/standard/`)

Conditions: Intel Xeon E5-2696 v4 (16 logical CPUs), 31 GiB, Linux 6.8, docker 29.9, PostgreSQL 16.15 with default
settings (`shared_buffers` 128 MB, `work_mem` 4 MB, `jit` on, `random_page_cost` 4); the instance is shared with
other databases and the host was not idle (load average 3.4 before, 7.3 after the run): expect ±30% on p95/p99 between
runs, plans and buffers are the stable part. Code under test: commit `849c15f` (the parent of this PR; the PR adds
no SQL object). Every compared pair returned the same business result.

What the plans show (`summary.md` has every number):

- A selective view query keeps its index when its quals are leakproof: lookup by id and batch `ANY` use `users_pkey`,
  at a fixed cost of the `core.plugin_may_read` gate (~1.2 ms server time and 14 extra buffers per query, vs 0.06 ms
  on the base table).
- `ILIKE` (prefix, contains, empty, unaccented), keyset `(lower(name), id) >`, and `ORDER BY lower(name)` /
  `ORDER BY created_at` through `users_public` / `users_directory` all read the whole of `core.users` (Seq Scan + Sort,
  973 buffers): 31-105 ms p50 vs 0.7-4 ms on the base table for the same rows. Exception: a low-selectivity prefix
  (`Nguyễn`, ~1/3 of the users) is slow on the base table too (33 ms p50 walking `users_name_sort_idx`).
- `plugin table JOIN users_public LIMIT 50` (plan §4.1's example): the view is not flattened into the join (Subquery
  Scan under a Materialize), so the join cannot use `users_pkey`: 50 x 49k comparisons, 227 ms p50 / 400 ms p95 (base
  table 1.2 ms). The two-step page-then-`ANY` variant returns the same rows in 3.6 ms p50. With a filter on the owner
  name before LIMIT (JOIN required): 184 ms p50.
- Members of the huge group sorted by name: Merge Join with a full Seq Scan of users and a **disk sort** (58 ms p50;
  base table 2.7 ms). Group member page by id: bitmap + sort (11 ms) vs an ordered index scan on the base table.
- `stats_audit_daily` filtered on `day` over 30 days: no partition pruning (17/17 partitions, 1M rows read,
  653 ms p50 / 988 ms p95 / 1.3 s cold). Filtering `occurred_at` on the base table prunes to 6/17 (89 ms p50).
  `stats_logins_daily`: 17/17 partitions, 458 ms p50 vs 37 ms.
- Full aggregates (`stats_users_by_status`, `stats_jobs`, `stats_plugins`, `group_member_counts` of the 10 biggest
  groups): the view costs about the same as the base-table query (same plan), the security barrier changes nothing.
- Concurrency (one pool of 4): 4 workers use the pool fully, 8 workers keep the same throughput and double the
  latency (queueing on the pool, no errors). Per pool: lookup ~1.8-1.9k q/s, batch 100 ~800 q/s, two-step page
  ~725-775 q/s, selective search ~47 q/s, JOIN page ~12-13 q/s.

Not measured: Large (defined in `fixtures/sizes.sh`, ~1 h of seeding, not run); a cold buffer/OS cache (shared
instance, see Method); API end-to-end latency (HTTP, Go handler, serialization); SECURITY DEFINER read functions (none
exist yet); several pods or PgBouncer; generic vs custom plans separately (the warm loop may run generic plans, the
EXPLAIN is a custom plan).
