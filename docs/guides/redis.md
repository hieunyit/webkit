# Redis

Redis là thành phần chuẩn của mọi bản triển khai: `serve` từ chối khởi động khi thiếu `WEBKIT_REDIS_URL`. Nó giữ cache phiên và quyền cho request đọc (số đo: docs/PERF.md) và bộ đếm giới hạn tần suất dùng chung giữa các pod. PostgreSQL vẫn là nguồn dữ liệu gốc, nên Redis hỏng thì app chậm hơn chứ không dừng. Các lệnh `migrate`, `partitions`, `create-admin` không cần Redis. Lý do và giới hạn: docs/adr/ADR-redis.md.

## Chạy trên máy dev
`docker compose up -d` đã có sẵn Redis (chỉ nghe ở `127.0.0.1:6379`, không mật khẩu). Đặt `WEBKIT_REDIS_URL=redis://localhost:6379/0` rồi chạy server.

## Triển khai
1. Đặt `WEBKIT_REDIS_URL` cho **mọi pod của app**. Production bắt buộc TLS: `rediss://user:mật-khẩu@host:6380/0`.
2. Helm: thêm khoá `WEBKIT_REDIS_URL` vào Secret của app, rồi sửa đường mạng cho đúng máy chủ Redis (mặc định mở `10.0.0.0/8` cổng 6379):
   ```yaml
   networkPolicy:
     egress:
       redis: { enabled: true, cidrs: [10.1.2.3/32], port: 6380 }
   ```
3. Cần `WEBKIT_KEYS_CSRF` (mọi pod dùng chung). Thiếu khoá này thì cache tự tắt và app ghi cảnh báo.

| Khoá cấu hình | Mặc định | Ý nghĩa |
|---|---|---|
| `redis.prefix` | `wk:<app.name>:<app.deploy_env>:` | Tiền tố của mọi key. Hai bản triển khai dùng chung Redis phải khác tiền tố |
| `redis.principal_cache` | `true` | Cache phiên và quyền cho request đọc. Đặt `false` để tắt riêng phần này |
| `limits.rate_limit_store` | `redis` | Nơi đếm giới hạn tần suất của search, nhập/xuất, client-errors, SSO và số dòng đọc hàng loạt. `postgres` đếm trong `core.rate_limits`; `memory` đếm riêng từng pod |

## Máy chủ Redis
- Đã kiểm với Redis 7.2. Dùng một endpoint có failover. **Không hỗ trợ Redis Cluster.**
- `maxmemory-policy volatile-ttl`. Không cần lưu xuống đĩa: mất dữ liệu chỉ làm chậm vài giây.
- User riêng, chỉ có quyền cần thiết:
  ```
  ACL SETUSER webkit on >MẬT_KHẨU resetkeys ~wk:webkit:production:* resetchannels -@all +ping +hello +client|setinfo +select +get +mget +set +del +sadd +smembers +pexpire +pttl +incrby +eval +evalsha +xgroup|create +xadd +xreadgroup +xautoclaim +xack +xdel
  ```
  Các lệnh `x*` là của hàng đợi việc nền (Redis Stream chỉ mang mã job; trạng thái và dữ liệu job vẫn ở PostgreSQL).
  Test `TestRedis_DocumentedACL*` kiểm rằng dòng ACL này đủ cho mọi lệnh app dùng: thêm lệnh mới thì sửa cả dòng này.

## Độ trễ của quyền
Khoá tài khoản, đăng xuất, đổi vai trò hay nhóm có hiệu lực ngay ở request kế tiếp, vì cache bị xoá khi giao dịch commit. Request ghi và `/auth/*` luôn đọc PostgreSQL.

Request đọc có thể chậm **tối đa 5 giây** khi:
- Redis không trả lời đúng lúc cần xoá cache;
- dữ liệu bị sửa ngoài app, ví dụ bằng `psql` hoặc job migrate;
- quyền hoặc tư cách thành viên vừa hết hạn theo ngày.

## Khi Redis hỏng
App vẫn chạy, vẫn khởi động được, đọc và đếm bằng PostgreSQL (bộ đếm bắt đầu lại từ 0). Cảnh báo `WebkitRedisFailing` bật sau 10 phút lỗi liên tục.
- Xem `webkit_redis_errors_total{op}`, `webkit_redis_operation_duration_seconds{op}` và `webkit_principal_cache_total{result}`.
- `result="invalidation_lost"` là số lần xoá cache không tới được Redis.
- Đổi sang máy chủ Redis khác: sửa `WEBKIT_REDIS_URL` rồi rollout. Không phải chuyển dữ liệu.
