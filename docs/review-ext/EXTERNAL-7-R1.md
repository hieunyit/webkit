# Review ngoài #7: phần R1

Phạm vi: mục 1 hàng 1-2, mục 3.3, mục 3.4 (phần `guard_plugin.go` và R-H2). Test chạy trên DB `webkit_r1`.

| Điểm | Kết luận | Bằng chứng | Cách sửa | Test |
|---|---|---|---|---|
| 1.1a `plugin_approved_list` coi NULL là "giữ nguyên danh sách"; `approved_capabilities = '{}'` nên mở hết | ĐÚNG | `202612221000_p7_plugin_hardening.sql:71` (`WHEN approved IS NULL THEN list`); `'{}'::jsonb -> 'core_read'` là NULL. Gọi qua `plugin_caller` (audit, event, job, notify) và `plugin_may_read` (mọi view) | Migration `202612231005_plugin_core_api_approval.sql`: thiếu mục nghĩa là không được cấp gì. Chỉ plugin chưa có dòng `core.plugins` dùng danh sách đã provision; job migrate ghi sẵn dòng `pending_approval` cho plugin trusted chưa duyệt, vì Init chạy trước `Sync`. Phía Go (`Manager.Capabilities`) cũng đóng ca này | `TestR_1_EmptyApprovalWithholdsEverything`, `TestR_1_UnapprovedTrustedInitHasNoCapability` |
| 1.1b `plugin_may_read` không kiểm `enabled` và `state = 'active'` | ĐÚNG MỘT PHẦN | Bắt buộc active ở mọi view sẽ làm hỏng nghĩa vụ dữ liệu (xuất dữ liệu cá nhân, ẩn danh, retention) của plugin đang bị tắt, vốn chạy trên role của plugin (contract §5) | Quyết định theo từng hàm và view (DECISIONS 2026-12-23): `stats_*`, `group_member_counts`, `notify_send` và mọi view mới cần active; view về người/nhóm và `audit_append`, `publish_event`, `enqueue_job` chỉ theo bản duyệt. Đã gộp `202612231001` và `202612231601` vào `202612231005` | `TestR_1_InactivePluginKeepsObligationsOnly` |
| 1.2a `Trip()` không gọi `applyPluginRead` | ĐÚNG | `go/internal/plugins/isolate.go`, hàm `Trip` | Gọi trong cùng transaction, trong savepoint: thu hồi lỗi thì plugin vẫn bị ngắt | `TestR_1_PluginReadFollowsState` |
| 1.2b Thoát sớm khi `!hasPluginRead()` làm sót GRANT | ĐÚNG MỘT PHẦN | `go/internal/plugins/approval.go`. Plugin đọc bị gỡ khỏi bản build thì quyền còn tới lần migrate kế tiếp (`provisionPlugins` luôn gọi apply), không phải vĩnh viễn | Bỏ nhánh thoát sớm | `TestR_1_PluginReadRevokedWhenReaderLeavesBuild` |
| 3.3a Hash cũ `sha256:` được nâng thành `sha256v2:` dù manifest chuyển sang trusted | ĐÚNG | `go/internal/plugins/plugins.go`, `Sync`: chỉ so capabilities | `legacyApproved`: chỉ nâng khi plugin là isolated, đúng phiên bản đã cài, không critical, không khai `limits` hay `dependencies`, tier khác heavy (các điều kiện sau phiên bản do sửa đổi 12:53 thêm, đã đọc lại và giữ). Hash cũ không được nâng thì đổi thành `retired:…`, để lần khởi động sau cũng không khớp | `TestR_1_LegacyApprovalNotCarriedToNewManifest`, `TestR_1_LegacyApprovalOnlyForDefaults` |
| 3.3b CODEOWNERS thiếu file | ĐÚNG | `.github/CODEOWNERS` | Thêm `/cmd/server/`, `/plugins/*/plugin.yaml`, `/go/webkit/`, `/go/internal/migrations/`, `/.github/workflows/`. Chỉ có tác dụng khi bật branch protection trên GitHub | `TestR_1_repo_codeowners` (hai file đầu) |
| 3.4 PoC 2 `<<lbl>> NOTIFY` (guard Go) | ĐÚNG | `guard_plugin.go`, `stmtStart` | Câu lệnh cũng bắt đầu sau nhãn PL/pgSQL; áp cho `NOTIFY`, `LISTEN`, `UNLISTEN`, `DO`, `RESET` | `TestR_1_PluginGuardLabelsAndQuotedFunctions` |
| 3.4 PoC 3 `pg_catalog."pg_notify"` | ĐÚNG | `guard_plugin.go`: bỏ qua token có ngoặc kép | Kiểm cả tên có ngoặc kép, gồm advisory lock và large object | `TestR_1_PluginGuardLabelsAndQuotedFunctions` |
| 3.4 PoC 4 R-H2 | ĐÃ SỬA | Review đọc bản trước khi sửa | Xem bảng trạng thái cuối PLUGIN-SECURITY-REVIEW.md | `TestR_1_PluginGuardForeignKeysNeverBlockCore`, `TestR_1_ProvisionRefusesBlockingConstraints` |

Ngoài phạm vi R1: PoC 1 và phần `check.mjs` của PoC 2 (T4).

Còn lại:
- Guard là phân tích tĩnh. Plugin isolated vẫn gọi được `pg_notify()` lúc chạy qua kết nối của nó, vì PostgreSQL cấp hàm này cho PUBLIC. Guard chỉ chặn trong migration.
- Plugin khởi động lần đầu ở mức isolated được duyệt bởi lần deploy (quyết định có từ P1), nên chưa có dòng `core.plugins` thì vẫn dùng danh sách đã khai.

## Đọc lại các sửa đổi 12:53-12:57 trong file của R1

| File | Sửa đổi | Kết luận |
|---|---|---|
| `plugins/caps.go` | Thêm điều kiện cho `legacyApproved` | Giữ: chặt hơn, hậu quả xấu nhất là phải duyệt lại. `TestR_1_LegacyApprovalOnlyForDefaults` |
| `plugins/plugins.go` | Chặn trên `Burst` bằng 2 lần `max_rate_limit` | Giữ: trước đó `limits.burst` không có trần. `TestR_1_TierLimits` |
| `webkit/plugins.go` | `plugins.max_rate_limit` mặc định 5000 | Giữ: khớp tài liệu; trước đó app dùng 1000 |
| `migrations/guard_plugin_fk.go` | Theo dõi DROP CONSTRAINT / COLUMN | Giữ ý tưởng, sửa 4 chỗ: bảng bị DROP rồi tạo lại không còn được kiểm; `DROP TABLE a, b` chỉ nhận bảng đầu; xoá một CHECK không tên làm quên mọi CHECK không tên của bảng; tên mặc định của FK tính sai khi dùng `SET NULL (cột)` hoặc có số ở cuối. `TestR_1_PluginGuardForeignKeysNeverBlockCore` |
| `pluginiso/core_deletes.go` | Từ chối mọi ràng buộc EXCLUDE có cột SET NULL | Thu hẹp: EXCLUDE bỏ qua dòng có NULL nên vô hại; chỉ từ chối khi điều kiện WHERE của nó phụ thuộc cột (ca này bản của R1 bỏ sót). Ca `exclude_where_null`, `ok_setnull_exclude` |
| `.github/CODEOWNERS` | Mở rộng `/cmd/server/`, thêm `/.github/workflows/` | Giữ, đã sửa plugin-isolation.md |
