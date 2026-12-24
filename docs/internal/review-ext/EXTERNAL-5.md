# Đánh giá bên ngoài #5: chuẩn API và giao diện/UX (người dùng gửi, 2026-12-12)

Trạng thái: **CHƯA XÁC MINH.** Agent nhận mục nào phải tự đọc code để kiểm chứng mục đó trước khi sửa. Đường dẫn và số dòng ghi trong bản đánh giá có thể đã lệch so với code hiện tại.

## Quyết định của người dùng (áp dụng ngay)
- **API chỉ dùng tiếng Anh.** Các trường `title`, `detail` và `errors[].message` trong mọi phản hồi problem+json đều viết bằng tiếng Anh và không đổi theo Accept-Language.
- UI (vi/en) tự dịch từ `code` (kèm pointer/parameter) qua các key i18n. Không ưu tiên hiển thị `detail`; `detail` tiếng Anh chỉ dùng khi chưa có key cho mã lỗi đó.

## Phần 1: API (người đánh giá chấm 7,1/10)

### B. Spec và code lệch nhau, gây lỗi thật khi chạy
1. `POST /users/{id}:disable`: spec có `dry_run`, nhưng handler (iam/users.go ~1084) không khai trường này và bật `DisallowUnknownFields`, nên gửi lên nhận 422 `unknown_field`.
2. `POST /auth/sessions/current:reauthenticate`: handler nhận `password`, nhưng spec chỉ có `code` và `webauthn_assertion`, kèm `additionalProperties: false`. Vì vậy reqvalidate chặn yêu cầu dùng `password`.
3. `POST /sso-providers/{id}:test`: spec mô tả `checks[].{name, status: ok|failed, detail}`, còn code trả `checks[].{name, ok, message}`.
4. `GET /me/permissions`:
   - query `scope=module:kind:id` dùng định dạng khác chuẩn `module.kind:id`;
   - output dùng tên trường `kind` thay vì `type`, và thiếu `name`.
5. `PATCH /role-bindings/{id}`: gửi `{}` làm `expires_at` bị ghi NULL, nên binding tạm thời thành vĩnh viễn. Cần tri-state: không gửi trường thì giữ nguyên, gửi `null` thì xoá.

### C. Các module xử lý request và output không đồng nhất
- **Media type của PATCH:**
  - Không route PATCH nào của core gắn `module.MergePatch()`.
  - me/iam/rbac dùng `httpx.DecodeMergePatch` cho cả POST/PUT, nên các route này nhận luôn `application/merge-patch+json`.
- **ETag và version:**
  - Các action sau trả object nhưng thiếu header ETag: 7 action của user, 2 action của service account, `POST /sso-group-mappings`, `privacy-notice`.
  - Schema của ServiceAccount, SavedFilter và Import thiếu trường `version`.
  - `PUT /privacy-notice` và `:sendPasswordReset` khai If-Match/412/428 trong spec nhưng code không kiểm.
- **Idempotency-Key:** khoá idempotency không băm query string, nên request có `?dry_run=true` bị trả lại nhầm kết quả của request khác.
- **Status code:**
  - UUID sai trên path trả 404, 400 hoặc 422 tuỳ module.
  - `dry_run` lúc nằm ở query, lúc nằm trong body.
  - CSV vượt giới hạn: code trả 413 nhưng spec ghi 400.
  - `GET /audit-events` dùng quyền `audit:export` nhưng spec không khai trong `x-permissions`.
- **batch:**
  - Không decode qua `httpx.Decode`, nên bỏ qua kiểm tra 415 và MaxJSONDepth.
  - `:batchInvite` trả 201 `{items}`, khác các endpoint lô còn lại (trả 200 BatchResult).

### D. Thông điệp lỗi
- Hơn 95% `detail` và `message` đang viết cứng bằng tiếng Việt, trong khi frontend lại ưu tiên hiển thị `detail` → giải quyết theo quyết định "API chỉ dùng tiếng Anh" ở trên.
- Lộ nguyên `err.Error()` của Go ra client: batch.go:285, notify/http.go:296, settings.go:531.
- `auth/login.go:401` trả FieldError có `message` rỗng, và gắn pointer `/new_password` cả ở màn hình chấp nhận lời mời, nơi trường tên là `/password`.
- Pointer sai chuẩn:
  - search trả `"pointer":"q"` (thiếu `/`; tham số query phải dùng `parameter`);
  - batch dùng `"/"` cho lỗi ở gốc, trong khi RFC 6901 quy định gốc là `""`.
- `client.ts:217` viết cứng chuỗi "Network error".
- Hai mã lỗi khác nhau cho cùng một lỗi: `precondition_failed` và `etag_mismatch`.
- Trường `required_permission` có lúc chứa `"super_admin"`, là mã role chứ không phải tên permission.

## Phần 2: Giao diện và UX (người đánh giá chấm 6,3/10)

### A. Mức áp dụng template
| Template | Mức áp dụng | Chỗ chưa áp dụng |
|---|---|---|
| ListPage | 7/13 | Inbox, Jobs, SSO, SCIM, DataHistory, EmailTemplates, UnusedTokens |
| DetailPage | 3/5 | RoleDetail, AuditEventDetail |
| FormDialog | 10/23 | Role, Binding, thêm thành viên, đổi email, đổi tên bộ lọc, passkey, re-auth MFA… |
| FormPage | 0/4 | Profile, SystemSettings, EmailTemplates, PrivacyNotice |
| HubPage | chưa có | 4 hub quản trị: IAM, RBAC, Security, System |

Ngoài ra, các tab của trang cài đặt cá nhân đang dùng lẫn lộn Card, ul, Table và table HTML thô.

### B. Bố cục
- **4 hub quản trị mỗi hub một kiểu:**
  - IAM dùng portal để đưa nút lên header;
  - ở RBAC, nút nằm dưới thanh tab;
  - Security đặt Export ở toolbar và tự vẽ h2;
  - System có 6 tab, gãy dòng trên tablet.
- **Phân quyền sai chỗ:** UnusedTokens cần quyền `user:manage` nhưng nằm trong `/admin/system`, nơi đòi `system:manage`. Breadcrumb "Quản trị" viết cứng `/admin/iam`, nên người không có quyền IAM bấm vào bị 403.
- **Trang chi tiết:**
  - User, Group, SA: sau khi tải xong thì không còn nút Back.
  - RoleDetail và AuditEventDetail: vẫn giữ h1 của hub và không đưa tên object lên breadcrumb.
- **Lỗi hiển thị:**
  - HomePage dùng LoadingState làm fallback cho slot rỗng, nên skeleton nháy mãi.
  - PermissionsCatalog truyền `description` mà không truyền `title`, nên phần mô tả bị mất.
  - UnusedTokensSection dùng biến `--wk-fg-muted` (sai tên, đúng là `--wk-muted-fg`).
  - DataTable bị bọc trong Card nên có 2 lớp viền (GroupMembersTab và các chỗ bọc DataRegion trong Card).
  - ImportWizard hiện 2 tiêu đề.
  - EnrollMfa lặp cảnh báo mã khôi phục 2 lần.
  - Nút danger trông nhạt, gần giống nút Huỷ.
  - Thanh lọc không thống nhất giữa nút "Thêm bộ lọc" kèm chip và dropdown; riêng ResourceList hiện cả hai.

### C. UX
- **DataTable:**
  - Không chọn được dòng bằng bàn phím (thiếu tabIndex, Enter/Space, focus ring).
  - CopyableValue không chặn sự kiện lan lên dòng (stopPropagation).
  - Menu cột không đóng khi click ra ngoài; nhấn Esc thì lại xoá lựa chọn dòng.
  - Ghim từ 2 cột trở lên thì các cột ghim đè lên nhau.
  - Mật độ hiển thị không đồng bộ với cài đặt tài khoản.
  - Chưa nối `onPageSizeChange`.
- **Dialog:**
  - Bấm X, Huỷ hoặc Esc khi đang nhập dở thì đóng luôn, không cảnh báo.
  - Hơn 13 modal không bọc trong `<form>`, nên nhấn Enter không gửi được. Gồm cả re-auth MFA (thiếu trạng thái loading/disabled), ConfirmDialog có ô gõ để xác nhận, và BulkRunDialog.
- **Xoá và thông báo:**
  - Xoá token, xoá bộ lọc đã lưu, thu hồi phiên: không hỏi xác nhận và nuốt lỗi.
  - "Gửi email thử" không có trạng thái loading, toast hay báo lỗi.
  - Banner thành công chỉ hiện đúng chữ "Lưu".
- **Luồng thao tác:**
  - Gán binding và tạo SA bắt gõ UUID, chưa có ô chọn có tìm kiếm.
  - Token của SA bắt gõ quyền bằng tay thay vì dùng PermissionPicker.
  - Mã khôi phục chưa có nút copy hay tải xuống.
  - Nút passkey ở EnrollMfa trỏ nhầm sang `/login/mfa`.
- **Ctrl+K:** không điều hướng được bằng ↑/↓/Enter, không giới hạn chiều cao, nuốt lỗi.
- **Inbox:** đánh dấu đã đọc nhưng chấm báo không tắt ngay (phải chờ lần poll 60 giây).
- **Mobile:**
  - Stepper tràn ở độ rộng 375px.
  - Topbar chật khi có CustomerSwitcher.
  - Link chính sách bảo mật ở LoginPage chỉ là `<span>`.
- **i18n:**
  - `mockupOverrides.ts` ghi đè khoảng 35 key và chứa khoảng 90 key riêng.
  - Key `validation.required` không tồn tại.
  - Dùng lại `nav.home` cho tab "Tổng quan", nên bản tiếng Anh hiện "Home".
  - Một số enum hiện giá trị thô: trạng thái job, import/export, `service_account`.
  - Thuật ngữ không thống nhất, ví dụ: "Gán quyền", "Role binding", "phân quyền"; "Chủ thể" và "Đối tượng".
