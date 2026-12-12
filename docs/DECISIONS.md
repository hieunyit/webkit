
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

## 2026-12-12: Helm giữ `audit.tamper_evidence: none`
Người dùng quyết định giữ mặc định `none` theo spec, khác với đề xuất M8 của bản đánh giá bên ngoài.

Môi trường cần chống sửa log audit thì tự bật `hash_chain` và cấp `WEBKIT_KEYS_AUDIT_HMAC`.

## 2026-12-12: SCIM không khoá/mở tài khoản tạo cục bộ
SCIM chỉ được tác động lên tài khoản do chính SCIM cấp (`scim_managed`). Gồm:
- khoá hoặc mở;
- vô hiệu hoá, kèm gỡ quyền và nhóm theo IAM-03;
- đổi tên, đổi email.

Tài khoản tạo cục bộ, kể cả đã liên kết IdP, thì SCIM nhận về 403. Admin cục bộ vẫn quản lý các tài khoản này.

SCIM vẫn được thêm tài khoản đó vào nhóm, trong giới hạn `sso.scim_grantable_permissions`. Lệnh không đổi gì (ví dụ active=true trên tài khoản đang hoạt động) vẫn được chấp nhận, để lần đồng bộ toàn bộ từ IdP không lỗi.

Hệ quả: khi nhân viên nghỉ việc, tài khoản cục bộ có liên kết IdP phải được khoá thủ công trong webkit, vì IdP không tự khoá được. Họ cũng không đăng nhập được qua IdP nữa, do IdP đã tắt tài khoản phía IdP.

Test: `TestEXT_M4_SCIMSourceScope`.

## 2026-12-12: Thao tác hàng loạt (J1): `go/platform/batch` + `Router.Batch`
- Gói public mới `go/platform/batch` (gói thứ 16). Module khai báo việc làm trên MỘT đối tượng (`Spec.Apply`, dùng lại đúng hàm service của endpoint đơn lẻ) và quyền cần cho từng đối tượng; gói lo phần còn lại: ids hoặc filter, giới hạn 200 (422 `batch_too_large` kèm `count`, `max`), một transaction với savepoint cho từng đối tượng, kiểm quyền theo scope của từng đối tượng, `all_or_nothing` (422 `batch_failed`, `errors[]` `{id, code, message}`) hoặc `per_item` (200, `results[]`), audit chung `batch_id`.
- `module.Router` thêm phương thức `Batch(path, h, opts...)`: phá vỡ cho ai tự cài đặt `module.Router` (chỉ fake trong test; module chỉ GỌI Router nên không bị ảnh hưởng). Router.Batch KHÔNG tự nới quyền (không tự thêm AnyScope): route mang đúng option của endpoint đơn lẻ.
- Mã lỗi mới trong catalog: `batch_too_large`, `batch_failed` (422).
- Không có If-Match theo từng đối tượng trong lô (một request nhắm nhiều đối tượng); mọi kiểm tra trạng thái/quyền khác giữ nguyên.
- Endpoint `/me/table-layouts/{key}` KHÔNG làm: bố cục bảng lưu qua `PATCH /me/preferences {table_layouts}` sẵn có; server kiểm tra kích thước (32 KB), số bảng (50), id cột, độ rộng 40-2000.
- Inventory `:batchDelete` chỉ xoá tài nguyên đã lưu trữ và không có DELETE đơn lẻ (luật x-has-history); audit `resource.delete` giữ lịch sử.

## 2026-12-12: npm scope `@hieunyit`
Tài khoản GitHub và npm của người dùng đều tên `hieunyit`. Vì vậy các gói npm đổi từ `@hieuny/webkit-*` sang `@hieunyit/webkit-*`, để khớp với điều kiện của GitHub Packages (scope phải trùng tên owner). Go module giữ nguyên `github.com/hieunyit/webkit`.
