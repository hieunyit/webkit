# Redis (tuỳ chọn)

Không cấu hình Redis thì webkit chạy đầy đủ chỉ với PostgreSQL. Có Redis thì request đọc nhanh hơn (số đo: docs/PERF.md). Lý do và giới hạn: docs/adr/ADR-redis-optional.md.

## Chạy trên máy dev
`docker compose up -d` đã có sẵn Redis (chỉ nghe ở `127.0.0.1:6379`, không mật khẩu). Đặt `WEBKIT_REDIS_URL=redis://localhost:6379/0` rồi chạy server.

## Bật khi triển khai
1. Đặt `WEBKIT_REDIS_URL` cho **mọi pod của app**. Production bắt buộc TLS: `rediss://user:mật-khẩu@host:6380/0`.
2. Helm: thêm khoá `WEBKIT_REDIS_URL` vào Secret của app, rồi mở đường mạng:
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

## Máy chủ Redis
- Đã kiểm với Redis 7.2. Dùng một endpoint có failover. **Không hỗ trợ Redis Cluster.**
- `maxmemory-policy volatile-ttl`. Không cần lưu xuống đĩa: mất dữ liệu chỉ làm chậm vài giây.
- User riêng, chỉ có quyền cần thiết:
  ```
  ACL SETUSER webkit on >MẬT_KHẨU resetkeys ~wk:webkit:production:* resetchannels -@all +ping +hello +client|setinfo +select +get +mget +set +del +sadd +smembers +pexpire +eval +evalsha
  ```

## Độ trễ của quyền
Khoá tài khoản, đăng xuất, đổi vai trò hay nhóm có hiệu lực ngay ở request kế tiếp, vì cache bị xoá khi giao dịch commit. Request ghi và `/auth/*` luôn đọc PostgreSQL.

Request đọc có thể chậm **tối đa 5 giây** khi:
- Redis không trả lời đúng lúc cần xoá cache;
- dữ liệu bị sửa ngoài app, ví dụ bằng `psql` hoặc job migrate;
- quyền hoặc tư cách thành viên vừa hết hạn theo ngày.

## Khi Redis hỏng
App vẫn chạy và đọc PostgreSQL. Cảnh báo `WebkitRedisFailing` bật sau 10 phút lỗi liên tục.
- Xem `webkit_redis_errors_total{op}`, `webkit_redis_operation_duration_seconds{op}` và `webkit_principal_cache_total{result}`.
- `result="invalidation_lost"` là số lần xoá cache không tới được Redis.
- Muốn bỏ hẳn Redis: xoá `WEBKIT_REDIS_URL` rồi rollout. Không phải chuyển dữ liệu.
