# Lệnh theo phạm vi thay đổi

Chạy từ gốc repo. Xem [README](../../README.md) để dựng môi trường. Các lệnh npm dùng workspace `web` đã cài dependency. Xem [phiên bản Node](../../web/package.json) và [Go](../../go.mod). Các target Go trong [Makefile](../../Makefile) mặc định dùng Docker. Chỉ trỏ `WEBKIT_TEST_DB` vào DB test riêng có thể xóa và tạo lại schema.

| Phạm vi | Sau khi sửa nguồn | Kiểm chứng |
|---|---|---|
| Plugin mới | [Tạo CRUD và cập nhật workspace](examples/simple-crud.md) | Test package vừa tạo, chạy preflight nhanh và kiểm tra quyền được sinh |
| Manifest, API plugin | `make plugin-sync` | Preflight nhanh cho plugin đang sửa, rồi `make plugin-check` cho gate plugin toàn repo |
| HTTP API lõi | `make gen-api` và `npm --prefix web run gen:api` | `make check-gen-api` và `npm --prefix web run check:api` |
| Catalog SQL hoặc profile | `make core-api-gen` | `make core-api-check` và `make core-api-compat BASE=origin/master` nếu đó là base của nhánh |
| CLI hoặc Developer MCP | `npm ci --prefix tools/webkit-plugin --ignore-scripts` | `npm --prefix tools/webkit-plugin test` |
| SDK | Ví dụ sửa Directory | `go test -count=1 ./go/module ./go/internal/platform/pluginiso` |
| Trang web | Test tệp liên quan, ví dụ `npm --prefix web test -- packages/webkit-ui/src/o3.templates.test.tsx` | `npm --prefix web run typecheck`, `npm --prefix web run lint`, `npm --prefix web run check:i18n` |
| Shell, import mới | `npm --prefix web run build` | `npm --prefix web run check:budget` trên bản vừa build |

## Lần đầu trên checkout mới

```sh
(cd web && npm ci)
npm ci --prefix tools/webkit-plugin --ignore-scripts   # cho context CLI và test CLI
make db                                                 # Postgres cho dev
```

DB test nên tách riêng, ví dụ `webkit_test`:

```sh
docker compose exec db createdb -U webkit webkit_test
export WEBKIT_TEST_DB='postgres://webkit:webkit@127.0.0.1:5432/webkit_test?sslmode=disable'
```

Thông tin đăng nhập phải khớp [compose](../../docker-compose.yml) của bạn. Target Go của Makefile chạy trong Docker.

## Vòng lặp nhanh và bước chốt

Khi đang sửa, chỉ chạy kiểm tra sát thay đổi. Gate đầy đủ để cho bước chốt.

| Lúc | Lệnh |
|---|---|
| Đang lặp, plugin | `node tools/webkit-plugin/bin/webkit-plugin.mjs preflight <id> --fast` (doctor, kiểu API, ESLint, diff capability) |
| Đang lặp, Go | `go test -count=1 -run <Test> ./<package đang sửa>` |
| Đang lặp, web | `npm --prefix web test -- <file test đang sửa>` |
| Ngay sau khi sửa manifest, OpenAPI hoặc query | Generator tương ứng và `make plugin-preflight` (kiểm file sinh, API web, i18n): không dồn tới cuối |
| Bước chốt, plugin | `node tools/webkit-plugin/bin/webkit-plugin.mjs preflight <id>` (thêm analyzer, go vet/test/build, gosec/govulncheck, audit, licenses), rồi `make plugin-check` |
| Bước chốt, nền tảng | `make lint`, test các package bị ảnh hưởng, `npm --prefix web run verify` khi đổi web |
| Hoàn tất | PR xanh trên CI. Kiểm tra local không thay CI |

`make test-ci` chạy các lệnh Go của CI (`-race`, độ phủ, benchmark chạy một lần) và cần `WEBKIT_TEST_DB`, `WEBKIT_TEST_REDIS`. Tệp test mới đặt tên theo hành vi ([go/AGENTS.md](../../go/AGENTS.md)).

## Kiểm tra plugin tại máy

Sau khi [cài dependency CLI](DEVELOPER-MCP.md), chạy lần lượt khi cần chẩn đoán, kiểm tra nhanh hoặc kiểm tra đầy đủ một plugin. Thay `inventory` bằng ID trong manifest.

```sh
wk=tools/webkit-plugin/bin/webkit-plugin.mjs
node "$wk" doctor inventory
node "$wk" preflight inventory --fast
node "$wk" preflight inventory
```

## Đọc đúng kết quả

- `preflight --fast` chạy doctor, kiểm tra kiểu API và ESLint khi có frontend phù hợp, rồi báo thay đổi quyền. Chế độ đầy đủ còn chạy analyzer, build, test, công cụ Go, npm audit và kiểm tra giấy phép khi đủ dependency. Đọc từng dòng SKIP. Dùng `--base <git-ref>` để chọn mốc so quyền, mặc định là `HEAD`.
- `make plugin-preflight` kiểm tra generated files, API web và i18n. Budget phụ thuộc bản build demo sẵn có. Nếu thấy SKIP hoặc dist cũ, build lại trước khi kết luận.
- Lint web quét `packages apps tests` và chạy quy tắc ESLint của plugin cho frontend đã đăng ký trong workspaces. Vitest cũng chạy `*.test.ts` và `*.test.tsx` trong các frontend này. Kiểm tra cả manifest và backend bằng `make plugin-check`. Dùng `npm --prefix web run verify` cho bộ kiểm tra web rộng hơn.
- Dùng `go test -v` để thấy test skip khi thiếu DB. Khi lỗi generated, sửa nguồn và chạy lại generator. Khi lỗi quyền, so manifest với snapshot và trạng thái duyệt trước khi đổi quyền.
