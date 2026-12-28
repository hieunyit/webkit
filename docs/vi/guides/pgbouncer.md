# Chạy webkit phía sau PgBouncer

Lý do cần: mỗi pod mở `db.max_conns` kết nối, thêm 1-2 kết nối LISTEN và một pool cho mỗi plugin (docs/PERF.md, mục "Sizing: replicas × plugins"). Khi có nhiều replica hoặc nhiều plugin, tổng này vượt `max_connections` của Postgres; server cảnh báo khi vượt 80% và từ chối khởi động khi vượt 100% (`webkit_db_connection_budget_ratio`, alert `WebkitDBConnectionBudgetHigh`). PgBouncer ở chế độ **transaction** cho phép hàng trăm kết nối client dùng chung vài chục kết nối tới server.

Đã thử với PgBouncer 1.25.2 (`edoburu/pgbouncer:v1.25.2-p0@sha256:7d7a27d9e90985cab5cf42256f5c13a3120baa4b055b69df37beb272b89b2340`), Postgres 16, pool_mode=transaction: một phần bộ test tích hợp Go (auth, rbac, jobs, iam, plugin isolation, webkit app, plugins/inventory) và một lượt k6 với 5 plugin. Kết quả: docs/PERF.md.

## Ứng dụng cần gì ở pooler

| Vấn đề | Thiết lập | Vì sao |
|---|---|---|
| Giao thức truy vấn | `db.query_exec_mode: cache_describe`, **hoặc** PgBouncer >= 1.21 với `max_prepared_statements > 0` (mặc định 200 từ bản 1.22) và giữ `cache_statement` mặc định | Mặc định pgx cache prepared statement có tên theo từng kết nối; ở chế độ transaction, truy vấn kế tiếp có thể rơi vào kết nối server khác (`prepared statement "stmtcache_..." does not exist`). |
| LISTEN/NOTIFY | `db.listen_url` (env `WEBKIT_DB_LISTEN_URL`) = thẳng tới Postgres, hoặc một database PgBouncer chế độ **session** | LISTEN đăng ký trên một phiên của server; ở chế độ transaction nó mất ngay sau câu lệnh và NOTIFY không bao giờ tới (đánh thức job/event, trạng thái plugin). 1 kết nối mỗi pod, 2 khi có plugin. |
| Tham số khởi tạo | `ignore_startup_parameters = extra_float_digits, statement_timeout, jit, plan_cache_mode` trong PgBouncer **và** `ALTER ROLE <app role> SET ...` trong Postgres (bên dưới) | pgx gửi `statement_timeout` và `jit=off` dưới dạng tham số khởi tạo (và `plan_cache_mode` khi `db.url` có đặt). PgBouncer từ chối tham số lạ, còn khi dùng `ignore_startup_parameters` (hoặc `track_extra_parameters`) thì chúng không được áp dụng cho phiên trên server: đo được `statement_timeout = 0`. Server ghi log ERROR lúc khởi động nếu phiên của nó không mang các giá trị này. |
| Migration | `db.migrate_url` (Job migrate, CronJob partitions) = thẳng tới Postgres | goose giữ advisory lock theo phiên; DDL có `CREATE INDEX CONCURRENTLY` không được tách qua nhiều kết nối server. |
| Kiểm tra ngân sách kết nối | `db.allow_overcommit: true` | Kiểm tra lúc khởi động so số pod × kích thước pool phía client với `max_connections`; khi đứng sau PgBouncer, phía server do `max_db_connections` của PgBouncer giới hạn. Tính giá trị đó theo công thức ở docs/PERF.md. |
| Role của plugin | `auth_user` + `auth_query` (hoặc liệt kê từng `webkit_plugin_<id>` trong `auth_file`) | Pool của plugin đăng nhập bằng role riêng qua cùng PgBouncer (DSN suy ra từ `db.url`). `statement_timeout` / `lock_timeout` / `idle_in_transaction_session_timeout` của chúng là thiết lập trên role, đặt lúc migrate, nên vẫn còn hiệu lực khi đi qua pooler. |

Hiện **chưa** dùng được `exec` và `simple_protocol`, dù chúng tránh được prepared statement: ở hai chế độ đó pgx không biết kiểu tham số và mã hoá `[]byte` của Go thành `bytea`, trong khi code do sqlc sinh ra truyền cột jsonb dưới dạng `[]byte` (ví dụ `core.sessions.pending`, payload của job, settings): `ERROR: invalid input syntax for type json`. Muốn dùng thì trước hết mọi thành phần phải có override sqlc `jsonb -> json.RawMessage`. `describe_exec` phần lớn chạy được nhưng thực hiện Describe và Execute trong hai lượt đi về, có thể rơi vào hai kết nối server khác nhau khi ở ngoài giao dịch (một test auth đã hỏng). Hãy dùng `cache_describe`: mỗi câu SQL mới tốn một lượt Parse+Describe trên mỗi kết nối client, sau đó chỉ còn một lượt Parse/Bind/Execute với kiểu tham số đã biết. Chế độ này tốn CPU database hơn prepared statement được cache (đo được khoảng +40% CPU database mỗi request), nên tốt nhất là dùng PgBouncer >= 1.21 có hỗ trợ prepared statement và giữ `cache_statement`.

## Phía Postgres (làm một lần, bằng superuser hoặc chủ database)

```sql
-- các thiết lập mà lẽ ra pgx gửi dưới dạng tham số khởi tạo (statement_timeout = db.statement_timeout)
ALTER ROLE webkit_app SET statement_timeout = '10s';
ALTER ROLE webkit_app SET jit = off;
-- đã thiết lập trước 2026-12-24? ứng dụng không còn ép custom plan (docs/vi/guides/postgres-tuning.md): gỡ bỏ thiết lập đó
ALTER ROLE webkit_app RESET plan_cache_mode;
-- người dùng auth_query cho PgBouncer: tra cứu qua hàm SECURITY DEFINER thay vì cấp quyền superuser đọc pg_shadow
CREATE ROLE pgbouncer_auth LOGIN PASSWORD '...';
CREATE SCHEMA IF NOT EXISTS pgbouncer AUTHORIZATION pgbouncer_auth;
CREATE OR REPLACE FUNCTION pgbouncer.get_auth(p_usename text) RETURNS TABLE(usename name, passwd text)
  LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS
  $$ SELECT usename, passwd FROM pg_shadow WHERE usename = p_usename $$;
REVOKE ALL ON FUNCTION pgbouncer.get_auth(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pgbouncer.get_auth(text) TO pgbouncer_auth;
```

Role của plugin không cần làm gì ở đây: `webkit migrate` tự đặt các giới hạn cho chúng (`ALTER ROLE webkit_plugin_<id> SET ...`).

## pgbouncer.ini (mẫu)

```ini
[databases]
; pool của ứng dụng (core + plugin). host = Postgres primary
webkit = host=postgres-primary port=5432 dbname=webkit
; alias chế độ session cho LISTEN, chỉ cần khi pod không tới thẳng Postgres được
webkit_listen = host=postgres-primary port=5432 dbname=webkit pool_mode=session pool_size=20

[pgbouncer]
listen_addr = 0.0.0.0
listen_port = 6432
pool_mode = transaction
auth_type = scram-sha-256
auth_file = /etc/pgbouncer/userlist.txt          ; "pgbouncer_auth" "<password>"
auth_user = pgbouncer_auth
auth_query = SELECT usename, passwd FROM pgbouncer.get_auth($1)
max_client_conn = 5000                           ; >= số pod x (db.max_conns + tổng pool của plugin)
default_pool_size = 20                            ; theo từng cặp (database, role): role của app và từng role plugin
max_db_connections = 60                           ; trần cứng số kết nối server của database
max_prepared_statements = 200                     ; >= 1.21: để cache_statement của pgx hoạt động
ignore_startup_parameters = extra_float_digits, statement_timeout, jit, plan_cache_mode
server_reset_query_always = 0
server_lifetime = 3600
server_idle_timeout = 600
client_tls_sslmode = require                      ; production: TLS ở cả hai chặng
client_tls_key_file = /etc/pgbouncer/tls/tls.key
client_tls_cert_file = /etc/pgbouncer/tls/tls.crt
server_tls_sslmode = verify-full
server_tls_ca_file = /etc/pgbouncer/tls/ca.crt
```

`default_pool_size` tính theo từng cặp (database, user): với 5 plugin sẽ có 6 pool, nên hãy chặn tổng bằng `max_db_connections`. Ở production, `db.url` phải dùng `sslmode=verify-full` tới PgBouncer (có kiểm tra khi nạp cấu hình).

## Giá trị Helm (ví dụ)

```yaml
config:
  db:
    max_conns: 10
    query_exec_mode: cache_statement   # PgBouncer >= 1.21 có max_prepared_statements; nếu không thì cache_describe
    allow_overcommit: true             # kết nối server do max_db_connections của PgBouncer giới hạn
  plugins:
    max_db_pool: 8
secrets:
  existingSecret: webkit-secrets       # chứa WEBKIT_DB_URL và WEBKIT_DB_LISTEN_URL
  appKeys:                             # WEBKIT_DB_LISTEN_URL đã có sẵn trong danh sách mặc định
    - WEBKIT_DB_URL
    - WEBKIT_DB_LISTEN_URL
    # ... các key mặc định còn lại
```

```bash
kubectl create secret generic webkit-secrets \
  --from-literal=WEBKIT_DB_URL='postgres://webkit_app:...@pgbouncer.db.svc:6432/webkit?sslmode=verify-full' \
  --from-literal=WEBKIT_DB_LISTEN_URL='postgres://webkit_app:...@postgres-primary.db.svc:5432/webkit?sslmode=verify-full' \
  ...
```

Job migrate và CronJob partitions đọc `WEBKIT_DB_MIGRATE_URL` từ `secrets.migrateSecret`: hãy trỏ thẳng tới Postgres. Nếu NetworkPolicy chặn egress, mở cả PgBouncer (6432) lẫn Postgres (5432, chỉ cho LISTEN). DSN của từng plugin suy ra từ `WEBKIT_DB_URL` (cùng host, user `webkit_plugin_<id>`), nên cũng đi qua PgBouncer; `WEBKIT_PLUGIN_<ID>_DB_URL` ghi đè cho một plugin.

## Thử trên máy

```bash
docker run -d --name pgb --network host \
  -v $PWD/pgbouncer.ini:/etc/pgbouncer/pgbouncer.ini:ro -v $PWD/userlist.txt:/etc/pgbouncer/userlist.txt:ro \
  edoburu/pgbouncer@sha256:7d7a27d9e90985cab5cf42256f5c13a3120baa4b055b69df37beb272b89b2340
# chạy test tích hợp Go qua PgBouncer (migrate trực tiếp trước: chạy các package này một lần không qua PgBouncer)
WEBKIT_TEST_DB='postgres://webkit:webkit@127.0.0.1:6432/webkit_test?sslmode=disable&default_query_exec_mode=cache_describe' \
WEBKIT_TEST_LISTEN_DB='postgres://webkit:webkit@127.0.0.1:5432/webkit_test?sslmode=disable' \
  go test -p 1 -count=1 ./internal/core/auth/ ./internal/core/rbac/ ./internal/core/jobs/ ./webkit/ ../plugins/inventory/...
```

Một số test hỏng khi đi qua pooler chế độ transaction là đúng thiết kế: các test về NOTIFY đánh thức worker và thông báo database giữa các pod (chúng LISTEN trên DSN của pool; `db.listen_url` có test riêng), và `TestDBStatementTimeoutWired` (tham số khởi tạo bị bỏ; hãy đặt trên role như phần trên).

## Quan sát

- `webkit_db_pool_*{plugin=""}` là pool core của một pod, `webkit_db_pool_*{plugin="<id>"}` là pool của từng plugin (phía client). `SHOW POOLS` / `SHOW STATS` của PgBouncer (hoặc pgbouncer_exporter) cho biết số client đang chờ (`cl_waiting`) và số kết nối server theo từng cặp (database, user): mỗi role plugin một dòng.
- Tải database theo plugin: mỗi plugin đăng nhập bằng `webkit_plugin_<id>`, nên `pg_stat_statements` và `pg_stat_activity` nhóm được theo role. Bật `pg_stat_statements` ([hướng dẫn tinh chỉnh Postgres](postgres-tuning.md), mục "Tìm truy vấn chậm"), chạy postgres_exporter (>= 0.15) với `--collector.stat_statements`, và xem hàng "Kết nối DB theo pool và role" trên dashboard Grafana của webkit (`pg_stat_statements_seconds_total` theo `user`, `pg_stat_activity_count` theo `usename`/`state`). Tra tức thời:

```sql
SELECT r.rolname, sum(s.calls) AS calls, round(sum(s.total_exec_time)) AS total_ms,
       round(sum(s.total_exec_time) / nullif(sum(s.calls), 0), 2) AS mean_ms, sum(s.rows) AS rows,
       pg_size_pretty(sum(s.wal_bytes)) AS wal
FROM pg_stat_statements s JOIN pg_roles r ON r.oid = s.userid
GROUP BY r.rolname ORDER BY total_ms DESC;
```
