# G2 giao diện (web/**)
Đã làm:
- webkit-ui theo kiểu shadcn: Radix Dialog/Tabs/Tooltip/Toast/DropdownMenu (file riêng trong components/), thêm Table, `useToast`/`ToastProvider`
  (gắn trong createApp). Button/Badge/Card/Skeleton/EmptyState/Input đã dùng cva + cn + token mockup từ trước. Select giữ `<select>` native
  (kiểu NativeSelect) vì form/test dùng option; API export cũ giữ nguyên. Menu người dùng ở AppShell dùng DropdownMenu (modal=false để axe sạch).
- Trang quản trị mới (webkit-app/src/pages/admin): UserActions (sửa PATCH /users/{id}, khoá/mở khoá, reset MFA; If-Match qua GET trước),
  SsoScimSections (lazy): IdP chỉ đọc + :test, CRUD ánh xạ nhóm (xoá If-Match "v{version}"), token SCIM (tạo, hiện token đúng 1 lần, thu hồi).
  Tab SSO/SCIM ẩn khi thiếu system:manage/group:manage; nút gắn disabledReason theo quyền. Route /session-expired (401 giữa phiên -> trang này).
- API chỉ có list + :test cho SSO provider (cấu hình ở file yaml) nên "CRUD provider" = xem + kiểm tra kết nối. Sửa kiểu SsoProviderAdmin/ScimToken theo OpenAPI.
- Storybook 8.6.19 (ghim) cho webkit-ui: 19 file story trong src/stories (mọi component chính), addon a11y. `npm run storybook:build` pass.
- Dọn: knip (knip.json) sạch; bỏ dep thừa (react-query ở core), thêm dep thiếu (react-i18next, react-table, @storybook/react); bỏ 8 key i18n core
  + 4 key override không dùng; bỏ export/default thừa.
- Test: webkit-app/src/admin.g2.test.tsx (11), tests/a11y.test.tsx thêm 4 trang, e2e axe (có tương phản) sáng+tối cho trang mới (5/5 pass trong docker).
- Token: --wk-success sáng #13804a -> #127a45 (mockup chỉ 4.48:1 trên success-soft, cần AA 4.5).
Kiểm: lint, typecheck, test 68 pass, build, check:i18n, check:budget 190.5 KB (<200), storybook:build, knip đều pass.
Ảnh: docs/screenshots/app-g2 (58 ảnh sáng/tối, thêm sso, scim, user-actions, user-edit, session-expired).
Nhận xét so với mockup: khớp bố cục/typo/màu ở login, shell, danh sách, chi tiết, cài đặt, trạng thái, lỗi. Còn lệch: danh sách thiếu chip lọc
  + bộ lọc đã lưu + đếm trên tab (.cnt) + cột Nhóm/MFA; nút "Xuất CSV" nằm ở toolbar bảng chứ không ở header trang; phân trang chỉ hiện khi >1 trang;
  chi tiết người dùng chưa có banner cảnh báo khi bị khoá và thẻ "Đang sở hữu"; ô chọn khách hàng ở topbar demo là select native.
Ngoài vùng: chỉ sửa web/** và docs (progress, screenshots).
