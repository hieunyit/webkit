# I2b web: RBAC + Audit
- RBAC (`pages/admin/rbac/*`, trang `AdminRbacPage` chỉ còn tab + `?role=<id>`): chi tiết role (GET /roles/{id}, lịch sử GET /roles/{id}/history),
  sửa (PATCH merge-patch, If-Match từ ETag đã cache, nút "Xem trước ảnh hưởng" gọi `dry_run=true`: số binding/user, quyền thêm/bỏ), xoá (DELETE + hộp xác nhận, 409 -> "đang được sử dụng"),
  role hệ thống chỉ xem (nút bị khoá kèm lý do). PermissionPicker: GET /permissions (phân trang), nhóm module, tìm kiếm, nhãn global-only. Tab "Danh mục quyền" chỉ xem (lọc module/từ khoá trên URL).
- Role binding: lọc server-side trên URL (bsubject, bsid, brole, bscope; không dùng `scope` vì là scope toàn cục), sửa hạn (PATCH expires_at), thu hồi (DELETE có xác nhận), gán mới có hạn.
  Lưu ý: spec không có GET /role-bindings/{id} và PATCH chỉ nhận `expires_at` => không có sửa scope (thu hồi rồi gán lại); không có ETag của binding nên gửi `If-Match: *` khi client chưa cache ETag (server chấp nhận). Nên I1 bổ sung `version`/ETag vào list hoặc GET theo id.
- Audit (`pages/admin/audit/*`): dropdown action từ GET /audit-actions (nhóm theo module), filter action/result/event trên URL, tên action là link `?event=<id>`; chi tiết GET /audit-events/{id}: actor, target, kết quả, IP, request id, bảng diff before/after (ô đổi tô màu, giá trị che `***`/`[REDACTED]`/{redacted:true} hiện "••••").
- i18n: `i18n/i2b.{vi,en}.json` (khoá `i2b.*`, `i2bAudit.*`, nạp trong createApp). Test: `admin.i2b.test.tsx` (10) + 3 trang axe trong tests/a11y.test.tsx.
- Kết quả: vitest 121 pass, build/knip(phần của tôi)/check:i18n/budget (167/170 KB) pass. Lint còn 2 lỗi ở service-accounts/serviceAccounts.test.tsx (I2a). typecheck lỗi ở createApp.tsx (PreferencesSync/onRateLimitWait) thuộc I2c.
