# Vòng lặp dev hằng ngày

Lệnh chạy từ gốc repo, trừ khi có `cd`. Cần Docker và Node.js. Các target Go trong [Makefile](../../../Makefile) chạy trong Docker; lệnh `go ...` gọi trực tiếp thì cần Go trên máy (phiên bản ở [go.mod](../../../go.mod)). Cài đặt lần đầu và các biến môi trường bắt buộc ở [README](../../../README.md#bắt-đầu-nhanh).

## 1. Bật dependency

```sh
docker compose up -d db redis mailpit    # Postgres :5432, Redis :6379, Mailpit SMTP :1025, UI http://localhost:8025
```

Nêu đủ tên service: `docker compose up -d` không kèm tên còn build image rồi chạy cả `migrate` và `webkit` (chiếm cổng 8080).

## 2. Chạy server

Đặt `WEBKIT_DB_URL`, `WEBKIT_REDIS_URL`, `WEBKIT_SMTP_URL` và các khoá `WEBKIT_KEYS_*` theo [README, bước chạy server](../../../README.md#3-chạy-server-demo-lõi--plugin-pluginsinventory). Giữ cùng một bộ khoá giữa các lần chạy (ví dụ trong file `.env`, đã được git bỏ qua, rồi `set -a; . ./.env; set +a`): đổi khoá thì dữ liệu đã mã hoá như TOTP không đọc được nữa. `config.strict` mặc định `true`: biến `WEBKIT_*` gõ sai, key lạ trong `webkit.yaml` hoặc khoá ngắn hơn 32 byte làm app dừng với `invalid config: ...` ([runbook](../runbook.md#20c-cảnh-báo-cấu-hình-lúc-khởi-động)).

```sh
go run ./cmd/server migrate                                  # sau khi pull hoặc thêm migration
go run ./cmd/server create-admin admin@example.test "Admin"  # một lần, in link mời
go run ./cmd/server serve                                    # :8080 (API, /api/docs), ops :9090
go run ./cmd/server routes                                   # route /api/v1 kèm quyền; lệnh này cũng chạy migration
```

Sửa mã Go thì dừng rồi chạy lại `serve`.

## 3. Giao diện

```sh
cd web
npm ci                                   # lần đầu hoặc khi lockfile đổi
npm run build                            # build các gói và apps/demo
npm run dev -w @hieunyit/webkit-demo     # Vite dev server
npm run storybook                        # xem riêng component
```

Vite dev server **không proxy `/api`**, nên chỉ dùng để xem giao diện. Để nối với server thật, đặt `WEBKIT_APP_BASE_URL=https://localhost:4174` trước khi chạy `serve`, rồi:

```sh
cd web
npm run build                                            # làm lại sau mỗi lần sửa giao diện
E2E_API=http://127.0.0.1:8080 node e2e/real/serve.mjs    # HTTPS cùng origin, proxy /api: https://localhost:4174
```

## 4. Sinh lại mã sau khi đổi nguồn

Sửa nguồn trước, chạy generator, không sửa tay file sinh ([luật cứng](../../ai/RULES.md#luật-cứng-hay-vấp)).

| Đã sửa | Sinh lại | Kiểm |
|---|---|---|
| `api/core.openapi.yaml` (thêm cả mục `x-changelog`) | `make gen-api` và `cd web && npm run gen:api` | `make check-gen-api`, `cd web && npm run check:api` |
| Spec hoặc `plugin.yaml` của plugin | `make plugin-sync` | `make plugin-preflight` |
| Query SQL hoặc migration mà sqlc đọc | `docker run --rm -v "$PWD":/src -w /src/<thư mục có sqlc.yaml> sqlc/sqlc:1.27.0 generate` | build và test package đó |
| Catalog hoặc profile `core_api` (`contracts/core-api/`) | `make core-api-gen` | `make core-api-check`, `make core-api-compat BASE=origin/master` |
| Khoá cấu hình (`go/platform/config/keys.go`) | `make gen-config-docs` | `make check-gen-config-docs` |
| API Go public | `make api-surface-update` | xem diff snapshot; thay đổi phá vỡ cần được duyệt |
| API của `web/packages/*` | `cd web && npm run update:api-surface`, thêm changeset | `npm run check:api-surface` |

Migration đã phát hành không được sửa: tạo file mới có timestamp lớn hơn file cuối.

## 5. Test nhanh khi đang sửa

```sh
make test                                          # mọi package Go; test cần DB bị skip
make test PKG=./go/module/...                      # chỉ package đang sửa
npm --prefix web test -- <file test đang sửa>
node tools/webkit-plugin/bin/webkit-plugin.mjs preflight <id> --fast
```

Test cần database: tạo DB riêng có tên chứa từ `test` (test xoá schema trong đó), không dùng DB `webkit`. `make` chạy container với `--network host` (biến `DOCKER_NET`), nên `localhost` trỏ tới Postgres và Redis của compose.

```sh
docker compose exec -T db createdb -U webkit webkit_test   # một lần
WEBKIT_TEST_DB='postgres://webkit:webkit@localhost:5432/webkit_test?sslmode=disable' \
  WEBKIT_TEST_REDIS='redis://localhost:6379/0' make test PKG=./go/module/...
```

Trên Docker Desktop (macOS/Windows) thêm `DOCKER_NET=` và dùng `host.docker.internal` thay cho `localhost`. `-p 1` vì các package dùng chung một database. Thêm `-v` để thấy test bị skip.

## 6. Gate đầy đủ trước khi mở PR

```sh
make build && make lint        # build, vet, gofmt, golangci-lint
make docs-check                # link và anchor của tài liệu
make check-gen-api
make plugin-check              # khi đụng plugin
(cd web && npm run verify)     # khi đụng web
```

Cộng thêm test Go có database (mục 5) với `./...`. Kiểm tra trên máy không thay CI: thay đổi chỉ xong khi CI trên PR xanh ([CONTRIBUTING](../../../CONTRIBUTING.md)). Bảng lệnh theo từng loại thay đổi: [docs/ai/TASKS.md](../../ai/TASKS.md).

## 7. Thêm plugin hoặc module

Chọn theo [bảng module hay plugin](module-vs-plugin.md).

```sh
npm ci --prefix tools/webkit-plugin --ignore-scripts             # một lần: dependency của CLI plugin
node tools/webkit-plugin/bin/webkit-plugin.mjs new <id> --crud   # sinh plugins/<id> và chạy sync
make tidy                                                        # dependency Go
(cd web && npm install)                                          # workspace mới trong lockfile
make plugin-preflight
```

Các bước tiếp theo (khai báo, migrate, test, ship): [viết module](module-authoring.md) và [plugin](../../en/guides/plugins.md).
