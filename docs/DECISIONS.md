
## 2026-12-11 — audit.tamper_evidence = object_lock: hoãn
- Đặc tả (dòng 1001, AUD-07 tuỳ chọn) cho phép none | hash_chain | object_lock. Hiện chỉ triển khai none và hash_chain; object_lock được chấp nhận trong config nhưng log cảnh báo "unsupported, ignored" và dùng hash_chain.
- Quyết định của chủ dự án: giữ nguyên, làm sau khi có nhu cầu tuân thủ WORM. Hướng làm: forward audit ra S3/MinIO Object Lock qua interface FileStore (go/internal/core/dataio).

## 2026-12-11 — Audit hash-chain: khoá một dòng giữ ngắn, không dùng sealer bất đồng bộ
- Sealer bất đồng bộ cần UPDATE audit_events sau khi ghi, trái AUD-05 (bất biến). Thông lượng ghi khi bật hash_chain có trần; muốn gỡ cần đổi đặc tả (vd. chain theo shard).

## 2026-12-12 — Thu hẹp public Go API (X8)
- Trước: 51 gói dưới `go/` import được từ ngoài (13 core + 12 `store` sqlc, 22 platform, migrations...). Sau: 15 gói, liệt kê ở `docs/guides/public-api.md`; còn lại chuyển (git mv) vào `go/internal/{core,migrations,platform,cmd}`.
- `go/platform/errors` và `go/platform/httpx` giữ đường dẫn public nhưng thành facade (alias kiểu, hàm bọc) của bản cài đặt trong `go/internal/platform`; phần chỉ khung dùng (SetBaseURL, WithRequestID, SetRouterFallbacks, Gate, mã lỗi đăng nhập/MFA/SSO...) không còn export ra ngoài.
- `cmd/server` giữ nguyên chỗ: nó chỉ import `go/webkit` + `examples/inventory`, giống project sinh ra, nên không cần chuyển vào `go/`. `tools/perf/hashpw` (cần `auth.HashPassword`) chuyển thành `go/internal/cmd/hashpw`.
- Phá vỡ API (downstream): import `go/core/*`, `go/migrations`, `go/platform/{csvlist,keys,log,longop,mail,metrics,middleware,ops,otel,ratelimit}` không còn biên dịch. Thay thế: `system.OpenAPIProvider` → `module.OpenAPIProvider` (alias, module cũ không phải sửa code); `UseCore(audit.New())` trong test → `UseCore(testkit.AuditCore())`. Project sinh bởi create-webkit-app không bị ảnh hưởng.
- Guard: `go/internal/apisurface` (TestL_X8_*) fail khi xuất hiện gói ngoài `internal` chưa nằm trong allow-list, hoặc code ngoài `go/` import `go/internal`.
