# Tinh chỉnh Postgres cho webkit (dành cho người vận hành)

webkit không đóng gói hay quản lý database: người vận hành tự chạy Postgres 16 (dịch vụ quản lý sẵn hoặc tự cài). Trang này liệt kê các thiết lập server đã dùng khi đo webkit và lý do, các thiết lập theo phiên mà ứng dụng tự đặt, và những gì cần bật để thấy truy vấn chậm. Số liệu lấy từ đợt rà soát hiệu năng (docs/PERF.md).

## Ứng dụng tự đặt gì trên kết nối của mình

Mọi kết nối trong pool pgx (`platform/db.ConnectWithOptions`) khởi đầu với các giá trị sau, trừ khi `db.url` ghi đè:

| Thiết lập | Giá trị | Vì sao |
|---|---|---|
| `statement_timeout` | `db.statement_timeout` (10 giây) | Spec 8.4. Câu lệnh quá giờ trả 503 + Retry-After, không phải 500. |
| `jit` | `off` | Biên dịch JIT tốn 100-400 ms mỗi truy vấn danh sách và không bao giờ có lợi với truy vấn OLTP. |

Vì vậy riêng webkit thì không cần đổi `jit` trên server. Đặt thêm ở mức server (bên dưới) có ích cho các phiên thủ công, Job migrate và pool plugin dùng URL riêng.

Ứng dụng không còn đặt `plan_cache_mode` (trước đây là `force_custom_plan` trên mọi phiên, cho tới đợt đo phân quyền cho máy ngày 2026-12-24, docs/PERF.md "plan_cache_mode"). Ép custom plan khiến mọi câu lệnh phải lập kế hoạch lại ở mỗi lần chạy, kể cả các câu lệnh bên trong hàm plpgsql `core_api.*`; việc lập kế hoạch chiếm 74% thời gian database của một plugin gọi nhiều từ máy. Vài truy vấn thực sự cần kế hoạch theo giá trị (bộ lọc kiểu `(@x = '' OR col = @x)` kèm con trỏ keyset, thứ mà generic plan trong cache không biến thành biên của index được) tự yêu cầu qua `db.CustomPlans`: chúng chạy dưới dạng câu lệnh không tên và được lập kế hoạch ở mỗi lần chạy. Tham số `plan_cache_mode` trong `db.url` vẫn áp dụng cho mọi pool, kể cả pool plugin.

## Thiết lập server (postgresql.conf / parameter group của dịch vụ quản lý)

Hãy bắt đầu từ bảng này với một máy hoặc instance database riêng có `RAM` GiB bộ nhớ và ổ SSD/NVMe. Điều chỉnh sau khi theo dõi `pg_stat_statements` một tuần.

| Thiết lập | Khuyến nghị | Lý do |
|---|---|---|
| `shared_buffers` | 25% RAM (ví dụ 4 GB trên máy 16 GB) | Tập dữ liệu nóng (users, sessions, role_bindings, partition audit hiện tại và index của nó) phải nằm trong cache. Mặc định 128 MB là quá nhỏ: riêng bộ audit 2 triệu dòng đã khoảng 1,1 GB. |
| `effective_cache_size` | 50-75% RAM | Chỉ là gợi ý cho planner (không cấp phát); giúp planner ưu tiên index scan trên bảng lớn. |
| `work_mem` | 16-32 MB | Tính cho mỗi node sort/hash, mỗi kết nối. Các phép sort trong webkit có giới hạn (keyset LIMIT 51-201); lớn nhất là sort xếp hạng tìm kiếm và hash aggregate của `count(*)`. Ngân sách: `max_connections x 2 x work_mem` phải vừa trong RAM bên cạnh shared_buffers. |
| `maintenance_work_mem` | 512 MB - 1 GB | VACUUM và `CREATE INDEX CONCURRENTLY` nhanh hơn trên các partition audit. |
| `random_page_cost` | `1.1` trên SSD/NVMe | Mặc định 4 dành cho đĩa quay và đẩy planner sang seq scan trên bảng từ 50k dòng. |
| `effective_io_concurrency` | `200` trên SSD | Bitmap heap scan (tìm kiếm trigram, bộ lọc audit) đọc trước các trang. |
| `max_connections` | ngân sách pool + 20% (xem dưới) | Mỗi kết nối tốn khoảng 10 MB cộng work_mem. Nên dùng pooler thay vì tăng giá trị này quá lớn. |
| `jit` | `off` | Cùng lý do ở trên, cho các phiên không đi qua pool của ứng dụng. |
| `plan_cache_mode` | để `auto` (mặc định) | Đừng đặt `force_custom_plan` ở mức server hay trên role ứng dụng: mọi câu lệnh sẽ bị lập kế hoạch lại (xem trên); truy vấn cần custom plan đã tự có. |
| `idle_in_transaction_session_timeout` | `60s` | Phiên nằm chờ trong giao dịch giữ khoá dòng (đầu chuỗi audit khi dùng hash_chain) và giữ mốc xmin (gây phình sessions, jobs, rate_limits). Ứng dụng không bao giờ nằm chờ trong giao dịch lâu hơn một lượt đi về. |
| `idle_session_timeout` | `0` (tắt) | Pool đã tự đóng kết nối nhàn rỗi (`db.max_conn_idle_time`, 5 phút); để server cắt chỉ tạo thêm nhiễu kết nối lại. |
| `lock_timeout` | `0` ở mức server; đặt theo phiên cho DDL | Câu lệnh của ứng dụng đã bị `statement_timeout` giới hạn. Job migrate và CronJob `webkit partitions` nên chạy với `lock_timeout` (xem mục "DDL" bên dưới). |
| `deadlock_timeout` | `1s` (mặc định) | Thứ tự khoá khi ghi theo lô là cố định (id đã sắp xếp) nên không dự kiến có deadlock; giữ mặc định để `log_lock_waits` báo các lần chờ > 1 giây. |
| `log_lock_waits` | `on` | Ghi log mọi lần chờ khoá lâu hơn `deadlock_timeout`: dấu hiệu đầu tiên của giao dịch dài đang giữ đầu chuỗi audit hoặc một dòng mà nhiều request cần. |
| `checkpoint_timeout` / `max_wal_size` | `15min` / từ `4GB` | Nếu không, các đợt ghi dồn (import, mời hàng loạt kèm audit) sẽ ép checkpoint vài giây một lần. |
| `wal_compression` | `on` (`lz4` nếu có) | Dòng audit và jsonb `changes` nén tốt; replica và backup nhận ít WAL hơn. |
| `autovacuum_max_workers` | `5` | Các bảng nóng bên dưới có thiết lập riêng và được vacuum thường xuyên; 3 worker có thể kẹt hết ở một partition audit lớn. |
| `autovacuum_vacuum_cost_limit` | `2000` (SSD) | Mặc định 200 khiến vacuum chạy rất chậm trên SSD; bảng thay đổi nhiều sẽ phình giữa hai lượt. |
| `track_io_timing` | `on` | Hiện thời gian đọc trong `EXPLAIN (ANALYZE, BUFFERS)` và `pg_stat_statements`. Rẻ trên Linux hiện đại (`pg_test_timing`). |

### Số kết nối và ngân sách pool

Số kết nối webkit mở:

```
replicas x (db.max_conns + 1 kết nối LISTEN + tổng trên các plugin của min(limits.db_pool, plugins.max_db_pool))
  + 1 Job migrate + 1 CronJob partitions + superuser_reserved_connections (3)
```

Ví dụ với mặc định của Helm (`max_conns: 10`, một plugin có `db_pool: 4`): 2 replica = 2 x 15 + 5 = 35; 8 replica = 125, vượt mức mặc định `max_connections = 100`. Khi đó hãy tăng `max_connections` (và RAM), giảm `db.max_conns`, hoặc đặt PgBouncer chế độ **transaction** trước các pool của ứng dụng. Kết nối LISTEN (đánh thức `jobs`) cần ngữ nghĩa phiên: trỏ thẳng tới Postgres hoặc tới một pool chế độ session. Pool plugin dùng các role đăng nhập riêng có `CONNECTION LIMIT` riêng (đặt lúc migrate) và cũng tính vào `max_connections`. Pool plugin mặc định là 2 (trần `plugins.max_db_pool` 8), và server tự tính ngân sách này lúc khởi động (cảnh báo khi vượt 80% `max_connections`, từ chối khi vượt 100% trừ khi có `db.allow_overcommit`); bảng tính kích thước ở docs/PERF.md, cách cài PgBouncer (`db.query_exec_mode`, `db.listen_url`) ở [pgbouncer.md](pgbouncer.md).

Chọn `db.max_conns` theo tải, không theo giới hạn: số kết nối cần ~= RPS x thời gian database trung bình mỗi request (định luật Little). 1200 RPS của `GET /users/{id}` chạy trên 10 kết nối mà không phải chờ (docs/PERF.md). Hãy tăng khi `webkit_db_pool_wait_duration_seconds_total` tăng liên tục mà CPU database vẫn còn dư.

### DDL: migration và CronJob partitions

- Index trên bảng lớn được tạo bằng `CREATE INDEX CONCURRENTLY` trong migration có đánh dấu `-- +goose NO TRANSACTION` (spec 7.3). goose chạy từng câu lệnh của file đó riêng lẻ; lần tạo concurrent bị hỏng để lại index INVALID mà migration sẽ xoá và tạo lại (`DROP INDEX CONCURRENTLY IF EXISTS` ở đầu).
- `core.audit_events` được chia partition, mà `CREATE INDEX CONCURRENTLY` không hỗ trợ bảng partition. Index audit mới phải được tạo concurrent trên từng partition rồi gắn vào (`CREATE INDEX ... ON ONLY`, sau đó `ALTER INDEX ... ATTACH PARTITION`). Partition do `webkit partitions` tạo sau này tự có mọi index của bảng cha.
- `webkit partitions` chạy từng DDL về partition trong giao dịch riêng với `lock_timeout = 2s` và thử lại tối đa 5 lần (xấu nhất khoảng 1 phút, nằm trong `activeDeadlineSeconds: 3600` của CronJob). Tạo partition và tách partition cũ cần khoá ACCESS EXCLUSIVE trên `core.audit_events`; nếu không có timeout, DDL sẽ xếp hàng sau một lượt đếm `include_total` hoặc trang export dài, và mọi lần ghi, đọc audit lại xếp hàng sau DDL.
- Khi đã được cấp, `DETACH PARTITION` giữ khoá đó trong lúc Postgres kiểm tra rằng không còn dòng `audit_pii` nào tham chiếu partition. `webkit partitions` chạy `VACUUM (ANALYZE)` trên cả hai bảng trước, ngoài khoá, để phép kiểm này chỉ cần đọc index: 2,1 triệu sự kiện, 5,0 giây -> 0,5 giây (docs/PERF.md). Thao tác ghi có audit phải chờ chừng đó mỗi tháng một lần: hãy để lịch CronJob ngoài giờ cao điểm (Helm `partitions.schedule`, mặc định 02:17). `DETACH PARTITION CONCURRENTLY` sẽ tránh được, nhưng Postgres từ chối khi còn partition DEFAULT, và webkit giữ partition DEFAULT để một lần lỡ CronJob không bao giờ làm hỏng thao tác ghi có audit (docs/DECISIONS.md). Alert `WebkitAuditPartitionMissing` kêu trước 7 ngày nếu tháng sau chưa có partition.

### Thông lượng của chuỗi hash audit

Với `audit.tamper_evidence: hash_chain`, mỗi thao tác ghi có audit giữ khoá trên dòng đầu chuỗi duy nhất trong hai lượt đi về cuối cùng và lúc COMMIT (fsync). Các thao tác ghi vì vậy bị nối tiếp ở đó: đo được khoảng 200-245 lượt ghi có audit mỗi giây trên một máy dev dùng chung, so với 600-710 lượt mỗi giây với `none` (docs/PERF.md). Trần là khoảng 1 / (2 x RTT + độ trễ commit): đặt ứng dụng gần database, để WAL trên ổ có độ trễ thấp, và giữ `synchronous_commit` bật (tắt đi thì crash có thể làm mất dòng audit). Thao tác theo lô, import và mời hàng loạt ghi toàn bộ sự kiện của mình trong một lần giữ khoá. Cách bật chuỗi: [chuỗi hash audit](audit-hash-chain.md).

## Tìm truy vấn chậm

### pg_stat_statements (luôn bật)

```
shared_preload_libraries = 'pg_stat_statements,auto_explain'   # cần khởi động lại
pg_stat_statements.max = 10000
pg_stat_statements.track = top
pg_stat_statements.track_utility = off
```

rồi chạy một lần cho mỗi database: `CREATE EXTENSION IF NOT EXISTS pg_stat_statements;` (bằng role migrate hoặc superuser; role ứng dụng không cần quyền gì, chỉ người vận hành đọc view này). Các truy vấn hữu ích:

```sql
-- tổng thời gian cao nhất
SELECT calls, round(total_exec_time) AS total_ms, round(mean_exec_time::numeric, 2) AS mean_ms, rows,
       shared_blks_hit + shared_blks_read AS blks, left(query, 120)
FROM pg_stat_statements ORDER BY total_exec_time DESC LIMIT 20;
-- đọc không trúng cache
SELECT left(query, 120), shared_blks_read, round(blk_read_time) FROM pg_stat_statements ORDER BY shared_blks_read DESC LIMIT 20;
```

### auto_explain và log truy vấn chậm

```
log_min_duration_statement = 250ms        # mọi câu lệnh chậm hơn phần database trong SLO của trang danh sách
auto_explain.log_min_duration = 500ms     # kế hoạch của câu lệnh chậm hơn mức này
auto_explain.log_analyze = on             # số dòng/thời gian thật (tốn thêm một ít ở mọi câu lệnh: giữ ngưỡng)
auto_explain.log_buffers = on
auto_explain.log_timing = off             # đo giờ từng node là phần đắt của log_analyze
auto_explain.log_nested_statements = on   # plpgsql (hàm core_api.* của plugin)
auto_explain.sample_rate = 1
log_autovacuum_min_duration = 1s
log_temp_files = 0                         # mọi sort/hash tràn xuống đĩa
log_lock_waits = on
```

`log_min_duration_statement` ghi cả tham số bind: chúng có thể chứa địa chỉ e-mail (đăng nhập, tìm người dùng). Hãy đặt log Postgres dưới cùng mức kiểm soát truy cập với log ứng dụng, hoặc đặt `log_parameter_max_length = 0`.

### Phát triển trên máy (docker compose)

File compose cho dev giữ nguyên thiết lập của image gốc. Để quan sát được như trên ngay trên máy, khởi động database với file ghi đè dưới đây (nó chỉ đổi `command` của `db`; volume dữ liệu được giữ, container khởi động lại một lần):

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

Sau đó chạy `docker compose exec db psql -U webkit <db> -c 'CREATE EXTENSION IF NOT EXISTS pg_stat_statements'` và đọc kế hoạch bằng `docker compose logs -f db`. File này có sẵn ở gốc repo với tên `docker-compose.pgstat.yml`.

## Những việc bảo trì bảng webkit tự làm

- Thiết lập autovacuum và fillfactor riêng cho các bảng thay đổi nhiều do migration `202612211001_q1_table_health.sql` đặt (lý do ghi trong file): sessions, idempotency_keys, jobs, outbox_events, event_deliveries, auth_throttle, rate_limits, notifications, audit_chain_head, và các partition audit (vacuum kích hoạt theo số dòng thêm để `count(*)` chỉ đọc index vẫn rẻ).
- Các job lưu giữ xoá dòng hết hạn hằng ngày (spec 7.4): job đã xong và outbox event đã giao sau 30 ngày, session/idempotency key 24 giờ sau khi hết hạn, thông báo sau 90 ngày, import/export sau khi hết hạn, sự kiện đăng nhập sau 90 ngày, dòng auth_throttle cũ, token dùng một lần đã hết hạn (lời mời, đặt lại mật khẩu, đổi e-mail). Partition audit được `webkit partitions` tách ra sau `audit.retention_months`.
- Sau một đợt xoá lớn, autovacuum thu hồi chỗ trống để dùng lại; file của bảng không nhỏ đi. Đừng chạy `VACUUM FULL` trên các bảng này ở production (khoá ACCESS EXCLUSIVE); dùng `pg_repack` nếu buộc phải thu nhỏ bảng.

## Các kiểm tra nên có cảnh báo

| Kiểm tra | Truy vấn | Ngưỡng |
|---|---|---|
| Giao dịch dài | `SELECT pid, now() - xact_start, state, left(query, 80) FROM pg_stat_activity WHERE xact_start < now() - interval '1 minute'` | có bất kỳ dòng nào, ngoài lúc migrate |
| Dòng chết trên bảng nóng | `SELECT relname, n_dead_tup, n_live_tup, last_autovacuum FROM pg_stat_user_tables WHERE schemaname = 'core' ORDER BY n_dead_tup DESC` | chết > sống trên sessions/jobs/rate_limits |
| Thiếu partition audit kế tiếp | alert `WebkitAuditPartitionMissing` (PrometheusRule của Helm) | 7 ngày trước khi tháng bắt đầu |
| Index không dùng | `SELECT indexrelname, idx_scan FROM pg_stat_user_indexes WHERE schemaname = 'core' ORDER BY idx_scan` | xem lại sau trọn một tháng có tải |
