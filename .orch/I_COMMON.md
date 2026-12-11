# Luật chung đợt I
Áp dụng toàn bộ .orch/G_COMMON.md, trừ những điểm sửa dưới đây.

## Tình trạng hiện tại
- Repo đã có git. Commit mốc là 042bd33.
- Bạn KHÔNG commit, KHÔNG sửa .git. Người điều phối sẽ commit.
- Trạng thái đang xanh: Go 272 test pass, golangci-lint 0 issue, web `npm run verify` pass (77 test, bundle 159,6/170 KB), Spectral 0 lỗi.

## Lệnh Go
Chạy qua docker và luôn thêm các tuỳ chọn sau:
- `-v webkit-gobuild:/root/.cache/go-build`
- `-e GOFLAGS=-buildvcs=false`

Lint: `make golangci`.

## DB riêng
Mỗi agent dùng một DB riêng: webkit_i1, webkit_i2a, webkit_i2b, webkit_i2c, webkit_i3. Tự tạo bằng createdb.

## Vùng của từng agent
- I1 (backend): go/**, api/core.openapi.yaml, migration dải 202612111600–202612111649.
- I2a (web Group, Service account): web/packages/webkit-app/src/pages/admin/groups/** và service-accounts/** (tạo mới).
- I2b (web RBAC, Audit): web/packages/webkit-app/src/pages/admin/rbac/** và audit/** (tạo mới).
- I2c (web User, Profile, Hệ thống, 429, prefs):
  - web/packages/webkit-app/src/pages/admin/users/**
  - pages/settings/**
  - pages/admin/system/**
  - web/packages/webkit-core/src/api/** (retry 429)
  - prefs
- I3 (vận hành): deploy/**.

## File web dùng chung
Gồm router/createApp, AdminIamPage, AdminRbacPage, AdminSecurityPage, AdminSystemPage và nav.
- Chỉ sửa từng đoạn nhỏ bằng Edit.
- Đọc lại file ngay trước khi sửa.
- Khi chuyển nội dung sang thư mục mới, để lại import và tab gọn ở file cũ.

## i18n
- KHÔNG sửa vi.json/en.json chung.
- Mỗi agent web tạo file riêng: `web/packages/webkit-app/src/i18n/<agent>.vi.json` và `<agent>.en.json`.
- Đăng ký file của mình bằng 1 dòng trong file nạp i18n. Đọc lại file đó ngay trước khi sửa.
- Đặt tiền tố key theo agent: i2a.*, i2b.*, i2c.*.

## Yêu cầu cho trang mới
- Gắn permission cho route, nav và nút.
- Có trạng thái loading, empty và error.
- Có xác nhận cho thao tác phá huỷ.
- Gửi If-Match khi spec yêu cầu.
- Dùng typed client api.GET/POST… và component webkit-ui.
- Bám mockup: xem docs/screenshots/mockup và docs/progress/G2b.md.
- Có test vitest và chạy axe (tests/a11y.test.tsx).

## Hoàn thành
- Web: `cd web && npm run build && npm run verify` pass, bundle ≤ 170 KB.
- Go: build, vet, gofmt sạch, golangci 0 issue, `go test -p 1 -count=1 ./...` 0 fail.
- Ghi docs/progress/<agent>.md.
- Báo cáo cuối tối đa 8 dòng, gửi đúng MỘT lần.
