# I2a - web Group + Service account (chi tiết)
- Group: `pages/admin/groups/{GroupDetail,GroupMembersTab,etag}.tsx`. Mở từ danh sách nhóm (`?tab=groups&gid=<id>`). Sửa (PATCH + If-Match), xoá (DELETE + If-Match, gõ tên để xác nhận), tab Thành viên (list, thêm bằng ô tìm user `GET /users?q=` + hạn, sửa hạn PATCH, gỡ DELETE; 403 chặn leo thang hiện Alert trong hộp thoại), Role binding (`GET /role-bindings?subject_type=group`), Lịch sử (DetailPage).
- Service account: `pages/admin/service-accounts/{ServiceAccountDetail,ServiceAccountTokensTab}.tsx` (`?tab=service-accounts&sa=<id>`). Sửa PATCH, :disable (lý do bắt buộc) / :enable, tab Token (list, tạo - token hiện MỘT lần + cảnh báo + copy, thu hồi có xác nhận), Lịch sử.
- If-Match của PATCH/DELETE thành viên = ETag của nhóm (client không tự suy ra từ path con): GET /groups/{id} rồi `api.getCachedEtag`.
- Thành viên source != manual: nút sửa/gỡ bị vô hiệu kèm lý do (spec trả 409 idp_managed).
- Lịch sử dùng DetailPage (không hiển thị IP/email nên không lộ giá trị đã che).
- i18n: `i18n/i2a.{vi,en}.json` (key `i2a.*`), đăng ký 2 dòng addResourceBundle trong createApp.tsx. AdminIamPage chỉ sửa đoạn nhỏ (import, url state gid/sa, onRowClick).
- Test: groups/groups.test.tsx (13), service-accounts/serviceAccounts.test.tsx (11) gồm axe.
- Bundle ban đầu 167,0/170 KB (JSON i18n vào chunk i18n; gần ngưỡng).
