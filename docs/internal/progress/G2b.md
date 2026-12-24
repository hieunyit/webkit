# G2b giao diện: đóng lệch mockup, giảm bundle, axe Storybook (web/**)
Đã làm:
- Danh sách người dùng: chip lọc (Trạng thái, Nhóm; lọc qua `status`/`group_id` trên URL), "Bộ lọc đã lưu" (GET/POST /me/saved-filters, target `admin.users`) kèm nút "Lưu bộ lọc",
  đếm trên tab (`?page_size=1&include_total=true`), cột MFA (`is_mfa_enrolled`), "Xuất CSV" ở header trang (ListPage tự chuyển khỏi toolbar khi có header). Chi tiết: banner khi bị khoá, bỏ nút "Quay lại" (đã có breadcrumb).
- Token/component: `--wk-row-py` 12->10px (hàng 2 dòng ~60px, mockup 57), cột chọn 40px (các cột khác tự chia thay vì width cứng), DataTable có `toolbarRight`.
- Bundle ban đầu 190,5 -> 152,7 KB gzip (ngưỡng check:budget hạ 200 -> 170): tách `FormField` khỏi Form.tsx (kéo react-hook-form+zod vào shell, ~17 KB), Radix Toast nạp lười (ToastViewport, chỉ khi có toast),
  menu người dùng (Radix DropdownMenu+Popper) nạp lười (shell/UserMenu.tsx, có nút giữ chỗ), `sideEffects` cho 3 package. Vendor chunk react/router/i18n giữ nguyên.
- axe cho Storybook: `npm run test:storybook-a11y` (web/e2e/storybook-axe.mjs: phục vụ storybook-static, mở từng story sáng+tối, axe WCAG2 A/AA gồm tương phản). 39 story x 2 theme: 0 vi phạm.
  Gắn CI: `npm run storybook:build` rồi `docker run --rm --ipc=host -v $PWD:/repo -w /repo mcr.microsoft.com/playwright:v1.49.1-jammy npm run test:storybook-a11y` (mã thoát 1 nếu vi phạm).
- Test mới: webkit-app/src/admin.g2b.test.tsx (3). Tổng 71 pass. e2e axe 5/5 trong docker. lint, typecheck, build, check:i18n, check:budget, storybook:build, knip đều pass.
- Ảnh: docs/screenshots/app-g2b (62 ảnh sáng/tối, thêm users-filtered, user-locked). Chụp lại: xem docs/internal/progress/B4.md (PW env + e2e/screenshots.mjs, OUT=...).
So sánh mockup (khớp / lệch):
| Màn | Khớp | Còn lệch |
|---|---|---|
| Danh sách | tab+đếm, chip, bộ lọc đã lưu bên phải, Xuất CSV/CTA ở header, bulk bar, thead subtle, MFA | cột Nhóm/Đăng nhập (SSO/mật khẩu) thiếu: API User không trả nhóm/phương thức đăng nhập; "Bộ lọc đã lưu" là select native, không có Radix; mockup có "Thêm bộ lọc" dạng một nút; khoảng breadcrumb-h1 lớn hơn ~10px |
| Chi tiết | avatar 48, badge chấm, banner khoá, aside 320, tab đếm | chưa có tab Nhóm/Quyền hiệu lực/Phiên/Token và thẻ "Đang sở hữu"; banner chỉ nêu chung, không có ngày tự khoá |
| Cài đặt (5 tab) | nav 200, alert MFA, thẻ .sec-h, bảng phiên, badge | cột "Thao tác" phiên và mô tả "Đổi lần cuối" phụ thuộc dữ liệu API; chiều cao hàng lệch 1-2px |
| Trạng thái dữ liệu | thẻ, vòng icon 44, skeleton, nút Thử lại primary, Lock | icon rỗng là Inbox (mockup Users); lưới trong app dùng cột theo viewport |
| Trang lỗi / 403 / 404 | thẻ giữa, vòng icon 48, 2 nút | giữ nguyên G2 |
| Đăng nhập/MFA/enroll | thẻ 400, SSO trên, Hiện/Ẩn, QR | chưa đối chiếu lại chi tiết ô OTP sau G2 |
| Wizard / 412 / 422 | stepper, bảng 3 cột, ring lỗi | chỉ xem được qua /showcase |
| Shell | topbar 56, sidebar 240, active soft, banner dưới topbar, Ctrl K | ô chọn khách hàng topbar (demo) là select native; mục "Tài nguyên" của module demo thay cho ô slot đứt nét |
