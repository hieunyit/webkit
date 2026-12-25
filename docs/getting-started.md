# Chạy webkit lần đầu

Đi từ checkout đến đăng nhập được vào server demo (lõi + plugin `plugins/inventory`). Chỉ dùng cho máy phát triển; triển khai thật xem [runbook](runbook.md).

Cần: Docker, Go 1.26, Node.js ^22.22.2, ^24.15.0 hoặc ≥ 26, `openssl`, `curl` (phiên bản: [COMPATIBILITY](COMPATIBILITY.md)). Chạy các lệnh từ gốc repo, trong cùng một shell.

## 1. Hạ tầng

```sh
docker compose up -d db redis mailpit
```

Bạn sẽ có Postgres (`localhost:5432`), Redis (`localhost:6379`) và Mailpit (http://localhost:8025).

## 2. Build giao diện

```sh
(cd web && npm ci && npm run build)
```

Bạn sẽ thấy `web/apps/demo/dist/index.html`.

## 3. Cấu hình qua env

```sh
k() { echo "1:$(openssl rand -base64 32)"; }
export WEBKIT_DB_URL='postgres://webkit:webkit@localhost:5432/webkit?sslmode=disable'
export WEBKIT_REDIS_URL='redis://localhost:6379/0'
export WEBKIT_SMTP_URL='smtp://localhost:1025?tls=none'
export WEBKIT_KEYS_PAGE_TOKEN="$(openssl rand -base64 32)"   # chuỗi bí mật thường, không đánh phiên bản
export WEBKIT_KEYS_TOTP="$(k)" WEBKIT_KEYS_CSRF="$(k)" WEBKIT_KEYS_SSO_COOKIE="$(k)"
export WEBKIT_APP_BASE_URL='https://localhost:4174'   # địa chỉ trình duyệt sẽ mở ở bước 5
```

Giữ nguyên các khoá này giữa các lần chạy: đổi khoá thì phiên và dữ liệu đã mã hoá (ví dụ secret MFA) không đọc được. Cấu hình còn lại đọc từ `webkit.yaml` ([tham chiếu](reference/config.md)). App kiểm cấu hình chặt (`config.strict` mặc định `true`): biến `WEBKIT_*` gõ sai hoặc khoá page token ngắn hơn 32 byte làm `serve` dừng với `invalid config: ...` nêu tên key (các tiền tố không được kiểm và ngoại lệ khác: [tham chiếu](reference/config.md)).

## 4. Database, tài khoản quản trị, server

```sh
go run ./cmd/server migrate
go run ./cmd/server create-admin admin@example.test "Admin"
go run ./cmd/server serve
```

Bạn sẽ thấy `migrations applied`, rồi một link mời dạng `https://localhost:4174/invite/...` (giữ lại), rồi log `listening` trên `:8080` và `ops listening` trên `:9090`. Cổng bận thì đổi bằng `WEBKIT_HTTP_ADDR` và `WEBKIT_SERVER_OPS_ADDR` (ví dụ `export WEBKIT_HTTP_ADDR=':8081'`), rồi dùng cổng mới trong lệnh `curl` dưới đây và trong `E2E_API` ở bước 5.

Kiểm tra ở shell khác:

```sh
curl -s http://localhost:9090/readyz    # HTTP 200, "status":"ok" cùng kết quả từng check
curl -s http://localhost:8080/healthz   # {"status":"ok"}
```

## 5. Đăng nhập

Cookie phiên luôn `Secure`, nên giao diện phải chạy qua HTTPS cùng origin với API. Ở shell khác:

```sh
cd web && E2E_API=http://127.0.0.1:8080 node e2e/real/serve.mjs
```

`E2E_API` phải trỏ tới cổng API của bước 4 (cổng trong `WEBKIT_HTTP_ADDR` nếu bạn đã đổi).

Mở link mời ở bước 4, chấp nhận cảnh báo chứng chỉ tự ký, đặt mật khẩu rồi đăng ký MFA (ứng dụng TOTP; `webkit.yaml` mặc định bắt buộc MFA). Bạn sẽ vào trang chủ của ứng dụng demo.

## Tiếp theo

- [Viết module](guides/module-authoring.md), [plugin](guides/plugins.md).
- Tạo dự án riêng: mục "Tạo dự án mới" trong [README](../README.md#5-tạo-dự-án-mới-create-webkit-app).
