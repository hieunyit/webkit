# Luật đợt L: DX cho module (trải nghiệm người viết module)

Áp dụng .orch/I_COMMON.md: lệnh Go chạy qua docker với GOFLAGS=-buildvcs=false và volume webkit-gobuild; không commit; không sửa .git. File do docker tạo ra thuộc root, chown lại về 1000. Không sửa tay code sinh của sqlc: sửa queries/*.sql rồi chạy `docker run --rm -u 1000:1000 -v /home/sysadmin/webkit:/src -w /src/<comp> sqlc/sqlc:1.27.0 generate`.

## Mục tiêu
Dựa trên docs/review-ext/EXTERNAL.md (D1, D2, D4, X1–X8) và EXTERNAL-2.md (phần DX). Viết module nghiệp vụ phải ngắn, khó viết sai, và không cần sửa core.

## Nguyên tắc
- Tương thích ngược: module đang có (examples/inventory và module core) phải chạy như cũ. API mới là opt-in. Nếu bắt buộc phá vỡ API thì ghi vào docs/DECISIONS.md.
- Mọi API mới cần có đủ ba thứ:
  - doc comment Go;
  - test;
  - một đoạn trong docs/guides/module-authoring.md (tạo file nếu chưa có).
- Không thêm dependency Go mới nếu chưa nêu lý do trong báo cáo.

## DB và migration
- DB test riêng: L1 dùng webkit_l1, L2 dùng webkit_l2, L3 dùng webkit_l3. Tạo bằng `docker exec webkit-db-1 createdb -U webkit <db>`.
- Biến môi trường test:
  - WEBKIT_TEST_DB và WEBKIT_TEST_DB_URL = postgres://webkit:webkit@localhost:5432/<db>?sslmode=disable
  - WEBKIT_TEST_MAILPIT = http://localhost:8025
  - WEBKIT_TEST_SMTP = localhost:1025
- Chạy test với `-p 1 -count=1`.
- Dải số migration: L1 202612121000–1099; L2 202612121100–1199; L3 202612121200–1299.

## File dùng chung
- Chỉ sửa từng đoạn nhỏ bằng Edit, và đọc lại file ngay trước khi sửa.
- Đặt tên test mới theo dạng TestL_<mã>.

## Hoàn thành khi
Toàn bộ các lệnh sau sạch, không có test nào fail:
- go build, vet, gofmt;
- `make golangci`;
- `go test -p 1 -count=1 ./... ../examples/...` (chạy trong thư mục go/).

Nếu có sửa web, chạy thêm `cd web && npm run verify` và phải pass.

Ghi tiến độ vào docs/progress/<agent>.md. Báo cáo cuối bằng tiếng Việt, tối đa 12 dòng, gửi đúng một lần.

## Việc chờ cho L3 (ghi lại từ yêu cầu của L2)
Trong examples/inventory/module.go thêm đoạn sau:
- `//go:embed api/inventory.openapi.yaml`
- `var openAPISpec []byte`
- `func (m *Module) OpenAPI() []byte { return openAPISpec }`

Module khi đó implement interface tuỳ chọn system.OpenAPIProvider. Nhờ vậy spec của inventory được gộp vào /api/docs.
