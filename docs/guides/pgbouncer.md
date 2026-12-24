# Running webkit behind PgBouncer (Q2)

Why: every pod opens `db.max_conns` + 1-2 LISTEN connections + one pool per plugin (docs/PERF.md "Sizing: replicas ×
plugins"). With many replicas or plugins that exceeds Postgres `max_connections`; the server warns above 80% of it and
refuses to start above 100% (`webkit_db_connection_budget_ratio`, alert `WebkitDBConnectionBudgetHigh`). PgBouncer in
**transaction** mode lets hundreds of client connections share a few dozen server connections.

Tested with PgBouncer 1.25.2 (`edoburu/pgbouncer:v1.25.2-p0@sha256:7d7a27d9e90985cab5cf42256f5c13a3120baa4b055b69df37beb272b89b2340`),
Postgres 16, pool_mode=transaction: Go integration subset (auth, rbac, jobs, iam, plugin isolation, webkit app,
plugins/inventory) and a k6 run with 5 plugins. Results: docs/PERF.md "Q — DBA: Q2".

## What the app needs from the pooler

| Concern | Setting | Why |
|---|---|---|
| Query protocol | `db.query_exec_mode: cache_describe`, **or** PgBouncer >= 1.21 with `max_prepared_statements > 0` (default 200 since 1.22) and the default `cache_statement` | pgx's default caches named prepared statements per connection; in transaction mode the next query may land on another server connection (`prepared statement "stmtcache_..." does not exist`). |
| LISTEN/NOTIFY | `db.listen_url` (env `WEBKIT_DB_LISTEN_URL`) = Postgres directly, or a **session**-mode PgBouncer database | LISTEN registers on a server session; in transaction mode it is lost after the statement and NOTIFYs never arrive (job/event wake-up, plugin state). 1 connection per pod, 2 with plugins. |
| Startup parameters | `ignore_startup_parameters = extra_float_digits, statement_timeout, jit, plan_cache_mode` in PgBouncer **and** `ALTER ROLE <app role> SET ...` in Postgres (below) | pgx sends `statement_timeout` (SEC-20) and `jit=off` as startup parameters (and `plan_cache_mode` when `db.url` sets one). PgBouncer rejects unknown ones, and with `ignore_startup_parameters` (or `track_extra_parameters`) they are not applied to the server session: measured `statement_timeout = 0`. The server logs an ERROR at start when its sessions do not carry these values. |
| Migrations | `db.migrate_url` (migrate Job, partitions CronJob) = Postgres directly | goose takes a session advisory lock; DDL with `CREATE INDEX CONCURRENTLY` must not be split across server connections. |
| Connection budget check | `db.allow_overcommit: true` | The startup check compares pods × client pool sizes with `max_connections`; behind PgBouncer the server side is bounded by PgBouncer's `max_db_connections` instead. Size that one with the formula of docs/PERF.md. |
| Plugin roles | `auth_user` + `auth_query` (or each `webkit_plugin_<id>` in `auth_file`) | Plugin pools log in as their own roles through the same PgBouncer (their DSN is derived from `db.url`). Their `statement_timeout` / `lock_timeout` / `idle_in_transaction_session_timeout` are role settings set at migrate time, so they survive the pooler. |

`exec` and `simple_protocol` are **not** usable today, although they avoid prepared statements: in those modes pgx does
not know the parameter types and encodes Go `[]byte` as `bytea`, and the sqlc-generated code passes jsonb columns as
`[]byte` (e.g. `core.sessions.pending`, job payloads, settings): `ERROR: invalid input syntax for type json`. They
would need the sqlc override `jsonb -> json.RawMessage` across all components first. `describe_exec` mostly works
but runs Describe and Execute in two round trips, which can land on different server connections outside a
transaction (one auth test failed). Use `cache_describe`: one Parse+Describe per new SQL text per client
connection, then a single Parse/Bind/Execute round trip with known parameter types; it costs more DB CPU than cached
prepared statements (measured ~+40% DB CPU per request), so prefer PgBouncer >= 1.21 with prepared statement support
and keep `cache_statement`.

## Postgres side (once, as a superuser or the DB owner)

```sql
-- the settings pgx would have sent as startup parameters (statement_timeout = db.statement_timeout)
ALTER ROLE webkit_app SET statement_timeout = '10s';
ALTER ROLE webkit_app SET jit = off;
-- set up before 2026-12-24? the app no longer forces custom plans (docs/guides/postgres-tuning.md): undo it
ALTER ROLE webkit_app RESET plan_cache_mode;
-- auth_query user for PgBouncer: a SECURITY DEFINER lookup instead of superuser access to pg_shadow
CREATE ROLE pgbouncer_auth LOGIN PASSWORD '...';
CREATE SCHEMA IF NOT EXISTS pgbouncer AUTHORIZATION pgbouncer_auth;
CREATE OR REPLACE FUNCTION pgbouncer.get_auth(p_usename text) RETURNS TABLE(usename name, passwd text)
  LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS
  $$ SELECT usename, passwd FROM pg_shadow WHERE usename = p_usename $$;
REVOKE ALL ON FUNCTION pgbouncer.get_auth(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pgbouncer.get_auth(text) TO pgbouncer_auth;
```

Plugin roles need nothing here: `webkit migrate` sets their guards (`ALTER ROLE webkit_plugin_<id> SET ...`).

## pgbouncer.ini (sample)

```ini
[databases]
; app pools (core + plugins). host = the Postgres primary
webkit = host=postgres-primary port=5432 dbname=webkit
; optional session-mode alias for LISTEN when Postgres is not reachable directly from the pods
webkit_listen = host=postgres-primary port=5432 dbname=webkit pool_mode=session pool_size=20

[pgbouncer]
listen_addr = 0.0.0.0
listen_port = 6432
pool_mode = transaction
auth_type = scram-sha-256
auth_file = /etc/pgbouncer/userlist.txt          ; "pgbouncer_auth" "<password>"
auth_user = pgbouncer_auth
auth_query = SELECT usename, passwd FROM pgbouncer.get_auth($1)
max_client_conn = 5000                           ; >= pods x (db.max_conns + sum of plugin pools)
default_pool_size = 20                            ; per (database, role) pair: the app role and each plugin role
max_db_connections = 60                           ; hard cap of server connections for the database
max_prepared_statements = 200                     ; >= 1.21: keeps pgx cache_statement working
ignore_startup_parameters = extra_float_digits, statement_timeout, jit, plan_cache_mode
server_reset_query_always = 0
server_lifetime = 3600
server_idle_timeout = 600
client_tls_sslmode = require                      ; SEC-18: TLS on both legs in production
client_tls_key_file = /etc/pgbouncer/tls/tls.key
client_tls_cert_file = /etc/pgbouncer/tls/tls.crt
server_tls_sslmode = verify-full
server_tls_ca_file = /etc/pgbouncer/tls/ca.crt
```

`default_pool_size` applies per (database, user): with 5 plugins there are 6 user pools, so cap the total with
`max_db_connections`. In production `db.url` must use `sslmode=verify-full` towards PgBouncer (config validation).

## Helm values (example)

```yaml
config:
  db:
    max_conns: 10
    query_exec_mode: cache_statement   # PgBouncer >= 1.21 with max_prepared_statements; else cache_describe
    allow_overcommit: true             # server connections are bounded by PgBouncer's max_db_connections
  plugins:
    max_db_pool: 8
secrets:
  existingSecret: webkit-secrets       # holds WEBKIT_DB_URL and WEBKIT_DB_LISTEN_URL
  appKeys:                             # WEBKIT_DB_LISTEN_URL is in the default list already
    - WEBKIT_DB_URL
    - WEBKIT_DB_LISTEN_URL
    # ... the other default keys
```

```bash
kubectl create secret generic webkit-secrets \
  --from-literal=WEBKIT_DB_URL='postgres://webkit_app:...@pgbouncer.db.svc:6432/webkit?sslmode=verify-full' \
  --from-literal=WEBKIT_DB_LISTEN_URL='postgres://webkit_app:...@postgres-primary.db.svc:5432/webkit?sslmode=verify-full' \
  ...
```

The migrate Job and the partitions CronJob read `WEBKIT_DB_MIGRATE_URL` from `secrets.migrateSecret`: point it at
Postgres directly. If the NetworkPolicy restricts egress, open both PgBouncer (6432) and Postgres (5432, LISTEN only).
Per-plugin DSNs are derived from `WEBKIT_DB_URL` (same host, user `webkit_plugin_<id>`), so they go through
PgBouncer too; `WEBKIT_PLUGIN_<ID>_DB_URL` overrides one.

## Testing it locally

```bash
docker run -d --name pgb --network host \
  -v $PWD/pgbouncer.ini:/etc/pgbouncer/pgbouncer.ini:ro -v $PWD/userlist.txt:/etc/pgbouncer/userlist.txt:ro \
  edoburu/pgbouncer@sha256:7d7a27d9e90985cab5cf42256f5c13a3120baa4b055b69df37beb272b89b2340
# run the Go integration tests through it (migrate directly first: run the same packages once without PgBouncer)
WEBKIT_TEST_DB='postgres://webkit:webkit@127.0.0.1:6432/webkit_test?sslmode=disable&default_query_exec_mode=cache_describe' \
WEBKIT_TEST_LISTEN_DB='postgres://webkit:webkit@127.0.0.1:5432/webkit_test?sslmode=disable' \
  go test -p 1 -count=1 ./internal/core/auth/ ./internal/core/rbac/ ./internal/core/jobs/ ./webkit/ ../plugins/inventory/...
```

Expected failures through a transaction pooler, by design: `TestP_P4b_NotifyWakesWorkersAndListenerReconnects` and
`TestP_P1_DBNotifyAcrossPods` (they LISTEN on the pool's DSN; `TestQ2_ListenURLBypassesPooler` covers
`db.listen_url`) and `TestDBStatementTimeoutWired` (startup parameter dropped; set it on the role as above).

## Observability

- `webkit_db_pool_*{plugin=""}` is the core pool of a pod, `webkit_db_pool_*{plugin="<id>"}` each plugin pool
  (client side). PgBouncer's own `SHOW POOLS` / `SHOW STATS` (or pgbouncer_exporter) show waiting clients
  (`cl_waiting`) and server connections per (database, user): one row per plugin role.
- Per-plugin DB load: each plugin logs in as `webkit_plugin_<id>`, so `pg_stat_statements` and `pg_stat_activity`
  group by role. Enable `pg_stat_statements` (docs/guides/postgres-tuning.md "Seeing slow queries"), run
  postgres_exporter (>= 0.15) with `--collector.stat_statements`, and use the Grafana row "Kết nối DB theo pool và
  role (Q2)" of the webkit dashboard (`pg_stat_statements_seconds_total` by `user`, `pg_stat_activity_count` by
  `usename`/`state`). Ad hoc:

```sql
SELECT r.rolname, sum(s.calls) AS calls, round(sum(s.total_exec_time)) AS total_ms,
       round(sum(s.total_exec_time) / nullif(sum(s.calls), 0), 2) AS mean_ms, sum(s.rows) AS rows,
       pg_size_pretty(sum(s.wal_bytes)) AS wal
FROM pg_stat_statements s JOIN pg_roles r ON r.oid = s.userid
GROUP BY r.rolname ORDER BY total_ms DESC;
```
