# Bản đánh giá bên ngoài số 4 (người dùng gửi ngày 2026-12-12), kèm kết quả xác minh của người điều phối

Bảng dưới ghi kết luận cho từng mục và đợt sẽ xử lý.

| Mục | Kết luận | Bằng chứng | Xử lý |
|---|---|---|---|
| 1. checkSuperAdminTarget bỏ sót super admin đang ở trạng thái locked/invited | **ĐÚNG** | Query `ListActiveSuperAdminsForUpdate` lọc `status='active'` (iam/queries/users.sql:151-157). Vì vậy target là super admin bị khoá thì `targetSuper=false`. Hai handler unlock và revokeInvitation cũng không gọi guard. | N6 |
| 2. grantCap không lọc theo scope khi tạo binding toàn cục; invite và thêm thành viên nhóm không qua cap | **ĐÚNG** | Khi `scope==nil` thì `scoped=false`, nên kết quả lấy cả các binding scoped (rbac/queries/rbac.sql:184-188, escalation.go:106). `validateInviteInput` và `checkGroupGrantable` đều không gọi cap. | N6 |
| 3. guard bỏ lọt danh sách bảng ngăn cách bằng dấu phẩy và TRIGGER ON | **ĐÚNG** | Đã chạy thử: `DROP TABLE shop.a, other.b`, `TRUNCATE shop.a, other.b`, `DROP/ALTER TRIGGER t ON other.tbl` đều lọt. Riêng `public.x` đứng một mình thì bị chặn. | N6 |
| 4a. confirmLink không gọi MFAClear khi user không có MFA, thiếu acct_ip | **ĐÚNG, mức thấp** | sso.go:496-498 chỉ gọi MFAClear khi `hasFactor`. | N6 |
| 4b. core.groups chưa có cột source | **MỘT PHẦN** | group_members đã có `source`; bảng groups thì chưa (nhóm do SCIM tạo không phân biệt được với nhóm do admin tạo). | N6 |
| 4c. role-bindings:batchDelete cho dò được binding có tồn tại hay không | **ĐÚNG, mức thấp** | `prepareDeleteBinding` gọi loadBinding và trả not_found trước khi kiểm quyền. Endpoint DELETE đơn lẻ cũng bị cùng lỗi. | N6 |
| 4d. /api/docs không có rate-limit | **ĐÚNG, mức thấp** | serve.go:124-126 | N6 |
| 4e. Dockerfile chưa pin image bằng sha256 | **ĐÚNG** | deploy/Dockerfile:4,11,33 | N5 |
| 5. Export users chạy nền bỏ qua group_id | **ĐÚNG, lỗi thật** | go/webkit/coreexports.go chỉ lọc theo status và q. | N2 |
| 6. DispatchEventsOnce không có recover, delivery kẹt ở trạng thái running | **ĐÚNG MỘT PHẦN** | safeStep đã bắt panic nên process không sập. Nhưng delivery đã commit `running` thì không có cơ chế thu hồi. | N2 |
| 7a. batchInvite vẫn N+1 ở bước validate | **ĐÚNG** | validateInviteInput chạy GroupExists/GetRoleInviteInfo cho từng dòng. | N6 |
| 7b. bulk.ts bỏ qua errors[] | **ĐÃ SỬA TRƯỚC** | Đợt M3 đã bỏ chế độ filter; bulk.ts:205-215 đọc errors[]. | — |
| 8. Commit đổi scope; token còn trong lịch sử git | **ĐÃ SỬA TRƯỚC** | Đã commit aa567e2. Lịch sử git đã được viết lại (xem DECISIONS, mục 2026-12-12). File dist/etag.d.ts thuộc thư mục dist đã gitignore; cần dọn dist trước khi pack. | N5 |
