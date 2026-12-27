# Postgres tuning for webkit (operator guide)

webkit does not ship or manage the database: the operator runs Postgres 16 (managed service or self-hosted). This
guide lists the server settings webkit was measured with and why, the per-session settings the app already sets, and
what to turn on to see slow queries. Numbers come from a performance review (docs/PERF.md).

## What the app sets on its own connections

Every pgx pool connection (`platform/db.ConnectWithOptions`) starts with these, unless the `db.url` overrides them:

| Setting | Value | Why |
|---|---|---|
| `statement_timeout` | `db.statement_timeout` (10 s) | Spec 8.4. A timed-out statement returns 503 + Retry-After, not 500. |
| `jit` | `off` | JIT compilation cost 100-400 ms per list query and never paid back on OLTP queries. |

So `jit` needs no server change for webkit itself. Setting it server-wide as well (below) also covers ad-hoc sessions,
the migrate Job and plugin pools that pass their own URL.

`plan_cache_mode` is no longer set by the app (it was `force_custom_plan` on every session until the machine
authorization profile of 2026-12-24, docs/PERF.md "plan_cache_mode"). Forcing custom plans re-planned every statement
on every execution, including the statements inside `core_api.*` plpgsql functions; planning was 74 % of the database
time of a machine-heavy plugin. The few queries that do need a plan made for their values (catch-all filters such as
`(@x = '' OR col = @x)` with a keyset cursor, which a cached generic plan cannot turn into index bounds) ask for one
themselves through `db.CustomPlans`: they run as unnamed statements, planned on each execution. A
`plan_cache_mode` parameter in `db.url` still applies to every pool, plugin pools included.

## Server settings (postgresql.conf / managed-service parameter group)

Start here for a dedicated DB host or instance with `RAM` GiB of memory and SSD/NVMe storage. Adjust after watching
`pg_stat_statements` for a week.

| Setting | Recommendation | Reason |
|---|---|---|
| `shared_buffers` | 25% of RAM (e.g. 4 GB on 16 GB) | The hot set (users, sessions, role_bindings, the current audit partition and its indexes) must stay cached. Default 128 MB is far too small: the 2M-row audit set alone is ~1.1 GB. |
| `effective_cache_size` | 50-75% of RAM | Planner hint only (no allocation); lets it prefer index scans over the large tables. |
| `work_mem` | 16-32 MB | Per sort/hash node, per connection. Sorts in webkit are bounded (keyset LIMIT 51-201); the search ranking sort and `count(*)` hash aggregates are the largest. Budget: `max_connections x 2 x work_mem` must fit in RAM next to shared_buffers. |
| `maintenance_work_mem` | 512 MB - 1 GB | Faster VACUUM and `CREATE INDEX CONCURRENTLY` on the audit partitions. |
| `random_page_cost` | `1.1` on SSD/NVMe | Default 4 is for spinning disks and pushes the planner to seq scans on 50k+ row tables. |
| `effective_io_concurrency` | `200` on SSD | Bitmap heap scans (trigram search, audit filters) prefetch pages. |
| `max_connections` | pool budget + 20% (see below) | Each connection costs ~10 MB plus work_mem. Prefer a pooler over a large value. |
| `jit` | `off` | Same reason as above, for sessions that do not go through the app pool. |
| `plan_cache_mode` | leave `auto` (the default) | Do not set `force_custom_plan` server-wide or on the app role: it re-plans every statement (see above); the queries that need custom plans already get them. |
| `idle_in_transaction_session_timeout` | `60s` | A session left idle in a transaction holds row locks (the audit chain head under hash_chain) and the xmin horizon (bloat on sessions, jobs, rate_limits). The app never idles inside a transaction for more than a round trip. |
| `idle_session_timeout` | `0` (off) | The pool already closes idle connections (`db.max_conn_idle_time`, 5 min); a server-side kill would only produce reconnect noise. |
| `lock_timeout` | `0` server-wide; set per session for DDL | App statements are bounded by `statement_timeout`. The migrate Job and the `webkit partitions` CronJob should run with `lock_timeout` (see "DDL" below). |
| `deadlock_timeout` | `1s` (default) | Lock ordering in batch writes is deterministic (sorted ids), deadlocks are not expected; keep the default so `log_lock_waits` reports waits > 1 s. |
| `log_lock_waits` | `on` | Logs any lock wait longer than `deadlock_timeout`: the first sign of a long transaction holding the audit chain head or a row many requests need. |
| `checkpoint_timeout` / `max_wal_size` | `15min` / `4GB`+ | Write bursts (imports, batch invites with audit) otherwise force checkpoints every few seconds. |
| `wal_compression` | `on` (`lz4` if available) | Audit rows and jsonb `changes` compress well; less WAL for replicas and backups. |
| `autovacuum_max_workers` | `5` | The hot tables below have per-table settings and are vacuumed often; 3 workers can be stuck on a large audit partition. |
| `autovacuum_vacuum_cost_limit` | `2000` (SSD) | Default 200 throttles vacuum to a crawl on SSD; high-churn tables then bloat between runs. |
| `track_io_timing` | `on` | Shows read time in `EXPLAIN (ANALYZE, BUFFERS)` and `pg_stat_statements`. Cheap on modern Linux (`pg_test_timing`). |

### Connections and the pool budget

Connections opened by webkit:

```
replicas x (db.max_conns + 1 LISTEN connection + sum over plugins of min(limits.db_pool, plugins.max_db_pool))
  + 1 migrate Job + 1 partitions CronJob + superuser_reserved_connections (3)
```

Examples with the Helm defaults (`max_conns: 10`, one plugin with `db_pool: 4`): 2 replicas = 2 x 15 + 5 = 35;
8 replicas = 125, which is above the default `max_connections = 100`. Either raise `max_connections` (and RAM), lower
`db.max_conns`, or put PgBouncer in **transaction** mode in front of the app pools. The LISTEN connection
(`jobs` wake-ups) needs session semantics: point it straight at Postgres or at a session-mode pool. Plugin pools
are separate login roles with their own `CONNECTION LIMIT` (set at migrate time) and count towards `max_connections`.
The plugin pool default is 2 (ceiling `plugins.max_db_pool` 8) and the server computes this budget at start
(warns above 80% of `max_connections`, refuses above 100% unless `db.allow_overcommit`); sizing table in
docs/PERF.md, PgBouncer setup (`db.query_exec_mode`, `db.listen_url`) in docs/en/guides/pgbouncer.md.

Size `db.max_conns` from load, not from the limit: connections needed ~= RPS x average DB time per request (Little's
law). 1200 RPS of `GET /users/{id}` ran on 10 connections without waiting (docs/PERF.md). Raise it when
`webkit_db_pool_wait_duration_seconds_total` keeps growing and the DB still has CPU to spare.

### DDL: migrations and the partitions CronJob

- Indexes on large tables are created with `CREATE INDEX CONCURRENTLY` in migrations marked `-- +goose NO TRANSACTION`
  (spec 7.3). goose runs each statement of such a file on its own; a failed concurrent build leaves an INVALID index
  that the migration drops and recreates (`DROP INDEX CONCURRENTLY IF EXISTS` first).
- `core.audit_events` is partitioned: `CREATE INDEX CONCURRENTLY` is not supported on a partitioned table. A new audit
  index has to be built per partition concurrently and attached (`CREATE INDEX ... ON ONLY`, then
  `ALTER INDEX ... ATTACH PARTITION`). Partitions created later by `webkit partitions` get every parent index
  automatically.
- `webkit partitions` runs each partition DDL in its own transaction with `lock_timeout = 2s` and retries up to 5
  times (~1 min worst case, inside the CronJob's `activeDeadlineSeconds: 3600`). Creating a partition and detaching an
  old one need an ACCESS EXCLUSIVE lock on `core.audit_events`; without the timeout the DDL would queue behind a long
  `include_total` count or export page and every audit write and read would queue behind the DDL.
- Once granted, `DETACH PARTITION` keeps that lock while Postgres checks that no `audit_pii` row still references the
  partition. `webkit partitions` runs `VACUUM (ANALYZE)` on both tables first, outside the lock, which makes that check
  index-only: 2.1M events, 5.0 s -> 0.5 s (docs/PERF.md). Audited writes wait that long once a month: keep the CronJob schedule off-peak (Helm `partitions.schedule`, default 02:17).
  `DETACH PARTITION CONCURRENTLY` would avoid it but Postgres refuses it while a DEFAULT partition exists, and webkit
  keeps the DEFAULT partition so a missed CronJob never makes audited writes fail (docs/DECISIONS.md). Alert
  `WebkitAuditPartitionMissing` fires 7 days before the next month has no partition.

### Audit hash chain throughput

With `audit.tamper_evidence: hash_chain` every audited write takes the single chain head row lock for its last two
round trips and its COMMIT (fsync). Writes are serialized there: measured ~200-245 audited writes/s on a shared dev
box versus 600-710/s with `none` (docs/PERF.md). The ceiling is ~1 / (2 x RTT + commit latency): keep the app close to
the database, put WAL on low-latency storage, and leave `synchronous_commit` on (turning it off would let a crash lose
audit rows). Batches, imports and batch invites append all their events under one lock acquisition.
How to turn the chain on: [audit-hash-chain.md](audit-hash-chain.md).

## Seeing slow queries

### pg_stat_statements (always on)

```
shared_preload_libraries = 'pg_stat_statements,auto_explain'   # restart required
pg_stat_statements.max = 10000
pg_stat_statements.track = top
pg_stat_statements.track_utility = off
```

then once per database: `CREATE EXTENSION IF NOT EXISTS pg_stat_statements;` (the migrate role or a superuser; the app
role needs no grant for this, only the operator reads the view). Useful queries:

```sql
-- top total time
SELECT calls, round(total_exec_time) AS total_ms, round(mean_exec_time::numeric, 2) AS mean_ms, rows,
       shared_blks_hit + shared_blks_read AS blks, left(query, 120)
FROM pg_stat_statements ORDER BY total_exec_time DESC LIMIT 20;
-- reads that miss the cache
SELECT left(query, 120), shared_blks_read, round(blk_read_time) FROM pg_stat_statements ORDER BY shared_blks_read DESC LIMIT 20;
```

### auto_explain and the slow query log

```
log_min_duration_statement = 250ms        # every statement slower than the list SLO's DB share
auto_explain.log_min_duration = 500ms     # the plan of statements slower than this
auto_explain.log_analyze = on             # actual rows/times (small overhead on every statement: keep the threshold)
auto_explain.log_buffers = on
auto_explain.log_timing = off             # per-node timing is the expensive part of log_analyze
auto_explain.log_nested_statements = on   # plpgsql (core_api.* functions of plugins)
auto_explain.sample_rate = 1
log_autovacuum_min_duration = 1s
log_temp_files = 0                         # any sort/hash that spills to disk
log_lock_waits = on
```

`log_min_duration_statement` logs bind parameters: they can contain e-mail addresses (login, user search). Keep the
Postgres log under the same access control as the app log, or set `log_parameter_max_length = 0`.

### Local development (docker compose)

The dev compose file keeps the stock image settings. To get the same visibility locally, start the database with the
override below (it only changes the `db` command; the data volume is kept, the container is restarted once):

```yaml
# docker-compose.pgstat.yml - docker compose -f docker-compose.yml -f docker-compose.pgstat.yml up -d db
services:
  db:
    command:
      - postgres
      - -c
      - shared_preload_libraries=pg_stat_statements,auto_explain
      - -c
      - pg_stat_statements.track=top
      - -c
      - auto_explain.log_min_duration=200ms
      - -c
      - auto_explain.log_analyze=on
      - -c
      - auto_explain.log_buffers=on
      - -c
      - auto_explain.log_timing=off
      - -c
      - log_min_duration_statement=100ms
      - -c
      - log_lock_waits=on
      - -c
      - log_temp_files=0
      - -c
      - random_page_cost=1.1
      - -c
      - jit=off
      - -c
      - track_io_timing=on
```

Then `docker compose exec db psql -U webkit <db> -c 'CREATE EXTENSION IF NOT EXISTS pg_stat_statements'` and read the
plans with `docker compose logs -f db`. The file ships at the repo root as `docker-compose.pgstat.yml`.

## Table maintenance done by webkit

- Per-table autovacuum and fillfactor for the high-churn tables are set by migration
  `202612211001_q1_table_health.sql` (rationale in the file): sessions, idempotency_keys, jobs, outbox_events,
  event_deliveries, auth_throttle, rate_limits, notifications, audit_chain_head, and the audit partitions
  (insert-triggered vacuum so index-only `count(*)` stays cheap).
- Retention jobs delete expired rows daily (spec 7.4): finished jobs and delivered outbox events after 30 days,
  sessions/idempotency keys 24 h after expiry, notifications after 90 days, imports/exports after expiry, and
  login events after 90 days, stale auth_throttle rows, expired one-time tokens (invitations, password resets, e-mail
  changes). Audit partitions are detached by `webkit partitions` after `audit.retention_months`.
- After a large retention delete autovacuum reclaims the space for reuse; the table file does not shrink. Do not run
  `VACUUM FULL` on these tables in production (ACCESS EXCLUSIVE lock); use `pg_repack` if a table must be shrunk.

## Checks worth alerting on

| Check | Query | Threshold |
|---|---|---|
| Long transactions | `SELECT pid, now() - xact_start, state, left(query, 80) FROM pg_stat_activity WHERE xact_start < now() - interval '1 minute'` | any, outside migrations |
| Dead tuples on hot tables | `SELECT relname, n_dead_tup, n_live_tup, last_autovacuum FROM pg_stat_user_tables WHERE schemaname = 'core' ORDER BY n_dead_tup DESC` | dead > live on sessions/jobs/rate_limits |
| Next audit partition missing | alert `WebkitAuditPartitionMissing` (Helm PrometheusRule) | 7 days before the month starts |
| Unused indexes | `SELECT indexrelname, idx_scan FROM pg_stat_user_indexes WHERE schemaname = 'core' ORDER BY idx_scan` | review after a full month of traffic |
