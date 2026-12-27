# Chạy webkit lần đầu

Đi từ checkout đến đăng nhập được vào server demo (lõi + plugin `plugins/inventory`), rồi tạo plugin đầu tiên và chạy test. Chỉ dùng cho máy phát triển; triển khai thật xem [runbook](runbook.md). Gặp lỗi thì tra [xử lý sự cố](guides/troubleshooting.md).

Cần: Git, Docker (có `docker compose`), Go ≥ 1.26 (CI dùng 1.27), Node.js ^22.22.2, ^24.15.0 hoặc ≥ 26, `openssl`, `curl` (phiên bản: [COMPATIBILITY](COMPATIBILITY.md)). Các target `make` chạy Go trong Docker; các lệnh `go run` và `go test` dưới đây cần Go cài trên máy. Chạy các lệnh từ gốc repo, trong cùng một shell.

```sh
git clone https://github.com/hieunyit/webkit.git && cd webkit
```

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

## 6. Plugin đầu tiên

Nghiệp vụ mới nằm trong `plugins/<id>/`. Dừng server ở bước 4 rồi chạy:

```sh
npm ci --prefix tools/webkit-plugin --ignore-scripts                 # một lần
node tools/webkit-plugin/bin/webkit-plugin.mjs new notes --crud
make tidy                                                            # thêm dependency Go của plugin vào go.mod
(cd web && npm install)                                              # thêm workspace của plugin vào lockfile
make plugin-preflight
```

`new` tạo `plugins/notes/` (manifest `plugin.yaml`, backend Go, migration, OpenAPI, frontend) và cập nhật file sinh: `cmd/server/plugins_gen.go`, `web/apps/demo/src/plugins_gen.ts`, `plugins.capabilities.json`, `plugins.lock`, `web/package.json`. Không sửa tay các file này. Commit chúng cùng plugin.

Build lại giao diện rồi migrate và chạy server:

```sh
(cd web && npm run build)
go run ./cmd/server migrate
go run ./cmd/server serve
```

Đăng nhập bằng super admin, mở **Hệ thống › Plugins** (`/admin/system?tab=plugins`) và bật `notes`: plugin mới có `default_enabled: false`. Nếu trạng thái là `pending_approval`, duyệt capability tại đó ([cách duyệt](../en/guides/plugins.md#isolation-levels-tiers-and-approval)). Sau đó menu **Notes** hiện với người có quyền `notes:read`; `notes:write` mới được tạo, sửa, xoá. Plugin mẫu gán hai quyền này cho các vai trò có sẵn trong `plugins/notes/backend/plugin.go`.

Không muốn giữ plugin thử: xoá `plugins/notes/` rồi `make plugin-sync` và `(cd web && npm install)`; kiểm `git diff` trước khi commit.

## 7. Chạy test

Test Go cần database có chữ `test` trong tên, vì [testkit](../../go/testkit/testkit.go) xoá và tạo lại schema:

```sh
docker compose exec -T db createdb -U webkit webkit_test   # một lần
export WEBKIT_TEST_DB='postgres://webkit:webkit@localhost:5432/webkit_test?sslmode=disable'
export WEBKIT_TEST_REDIS='redis://localhost:6379/0'
go test ./plugins/notes/backend/...                        # test sát thay đổi
make test                                                  # toàn bộ Go
```

Không đặt `WEBKIT_TEST_DB` thì test cần database bị **bỏ qua**, không phải đã đạt. Đặt `WEBKIT_TEST_REQUIRE_DB=1` để thiếu URL là lỗi.

```sh
(cd web && npm run typecheck && npm test)   # kiểu và test giao diện
make docs-check                             # nếu đổi tài liệu
```

Trước khi mở PR, xem [vòng lặp dev và cổng kiểm](guides/dev-loop.md). CI trên PR là nơi quyết định cuối.

## Tạo dự án riêng

`create-webkit-app` sinh một dự án dùng webkit như thư viện, không chép mã khung. Vì các gói npm chưa được publish, trỏ nó vào checkout:

```sh
(cd web && npm run build:libs)
node tools/create-webkit-app/index.mjs my-app --webkit-path . --dir ../my-app
```

Làm tiếp theo `README.md` trong thư mục vừa sinh. Tuỳ chọn: [create-webkit-app](../../tools/create-webkit-app/README.md).

## Tiếp theo

- Thêm route, quyền, extension: [viết module](guides/module-authoring.md), [plugin](../en/guides/plugins.md), [ví dụ Inventory](../../plugins/inventory/README.md).
- Giao diện: [tham chiếu SDK web](reference/web/README.md).
- Gọi API từ ngoài: [API công khai](guides/public-api.md).
