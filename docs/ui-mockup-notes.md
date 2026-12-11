# Ghi chú Mockup giao diện chuẩn webkit (`Mockup giao diện chuẩn webkit.html`)

Trích từ 16 màn hình trong mockup (8 màn Sáng + 8 màn Tối, DOM giống nhau hoàn toàn, chỉ đổi biến CSS `--wk-*` ở `:root`).

## 1. Design Tokens

### Màu sắc (Light vs Dark)
| Token | Sáng (`:root`) | Tối (`.dark` / `[data-theme="dark"]`) | Dùng cho |
|---|---|---|---|
| `--wk-bg` | `#f8f9fb` | `#0d1015` | Nền trang chính |
| `--wk-surface` | `#ffffff` | `#141920` | Card, topbar, sidebar, input, bảng, dialog |
| `--wk-subtle` | `#f2f4f7` | `#1b222b` | Header bảng, ô tìm topbar, avatar, badge mut, input readonly |
| `--wk-fg` | `#111318` | `#e7ebf1` | Chữ chính |
| `--wk-muted` | `#5c6370` | `#949eae` | Chữ phụ, label cột, breadcrumb, icon phụ |
| `--wk-border` | `#e4e7ec` | `#262e39` | Viền mảnh 1px |
| `--wk-primary` | `#1d5fd1` | `#5b97ff` | Nút chính, link, tab/nav active, checkbox accent |
| `--wk-primary-fg` | `#ffffff` | `#0d1015` | Chữ trên nền `--wk-primary` |
| `--wk-primary-soft` | `#eef3fd` | `#16243d` | Nền nav active, dòng bảng đã chọn, badge pri, focus ring |
| `--wk-success` | `#13804a` | `#3ccb8a` | Trạng thái Hoạt động, Chống phishing |
| `--wk-success-soft` | `#e9f6ef` | `#12261d` | Nền badge thành công |
| `--wk-warning` | `#b45309` | `#f2a23a` | Bị khoá, sắp hết hạn, banner bảo mật, icon cảnh báo |
| `--wk-warning-soft` | `#fff7e8` | `#2a2112` | Nền banner bảo mật, alert warn, badge warn |
| `--wk-danger` | `#c0352b` | `#f0614f` | Lỗi, nút nguy hiểm, viền lỗi, card đếm lỗi |
| `--wk-danger-soft` | `#fdeeec` | `#2c1614` | Nền alert bad, badge err, focus ring lỗi |
| `--wk-env-dev` | `#0e7c66` | `#3cc4a0` | Nhãn môi trường DEV |
| `--wk-env-staging` | `#b45309` | `#f2a23a` | Nhãn môi trường STAGING |
| `--wk-env-prod` | `#c0352b` | `#f0614f` | Nhãn môi trường PROD |
| `--wk-on-env` | `#ffffff` | `#0d1015` | Chữ trên nền env đặc |
| `--wk-overlay` | `rgba(17,19,24,.45)` | `rgba(0,0,0,.6)` | Nền mờ modal/dialog |
| `--wk-sk` | `#e9ecf1` | `#212934` | Thanh skeleton |

### Typography, Radius, Shadow, Spacing
- **Font**: `Inter, system-ui, sans-serif` (`-webkit-font-smoothing: antialiased`), mono: `'JetBrains Mono', ui-monospace, monospace` (`--wk-mono`).
- **Cỡ chữ / line-height**:
  - Body/mặc định: `14px / 20px` (weight 400).
  - Nhỏ (`.sm`, `.help`, `.err`, `.mono`, breadcrumb, thead, badge, kbd, section header nav): `12px / 16px`.
  - Tiêu đề trang (`h1`): `24px / 32px`, `font-weight: 600`, `letter-spacing: -0.01em`.
  - Tiêu đề card login / dialog / trang lỗi (`h1`/`h2`): `20px / 28px`, `font-weight: 600`.
  - Tiêu đề mục (`.sec-h h2`): `16px / 24px`, `font-weight: 600`.
  - KPI số liệu: `24px / 32px`, `font-weight: 600`, `font-variant-numeric: tabular-nums`.
- **Radius**: `--wk-r-1: 4px` (nav item, env badge, kbd, btn sm, skeleton), `--wk-r-2: 8px` (btn, input, alert, logo, bulk bar, search box), `--wk-r-3: 12px` (card, dialog, bảng), pill: `11px` (badge h=22), `14px` (chip lọc h=28, avatar 28px), `16px`/`24px` (avatar 32/48px).
- **Shadow**:
  - Sáng: `--wk-shadow-1: 0 1px 2px rgba(16,24,40,.05)`, `--wk-shadow-2: 0 4px 12px rgba(16,24,40,.08)`, `--wk-shadow-3: 0 16px 40px rgba(16,24,40,.18)`.
  - Tối: `--wk-shadow-1: 0 1px 2px rgba(0,0,0,.4)`, `--wk-shadow-2: 0 6px 20px rgba(0,0,0,.45)`, `--wk-shadow-3: 0 20px 48px rgba(0,0,0,.6)`.
- **Icon**: Lucide stroke `1.75`, kích thước `12px` (lock/info inline), `14px` (copy/chevron/arrow/download), `16px` (nav/btn/alert), `18px` (chuông/thiết bị), `20–24px` (card empty/error).
- **Spacing chuẩn**: Topbar `56px`, Sidebar `240px` (`padding: 16px 12px`), Main `padding: 24px 32px`, gap dọc nội dung `16px`, Card padding `20px` (login `32px`, dialog header `20px 24px 0`, body `16px 24px`, footer `16px 24px`).

## 2. Danh sách 8 màn hình (x2 Sáng/Tối)
1. **Đăng nhập và MFA** (`/login`, `/login/mfa`, `/login/enroll`): 3 thẻ `400px` đặt trên nền `--wk-bg`.
2. **Danh sách (ListPage)**: AppShell + banner bảo mật + Người dùng và nhóm (tabs, filter bar, bulk bar, bảng 6 dòng, phân trang).
3. **Chi tiết (DetailPage)**: AppShell + Breadcrumb + Header avatar 48px + Alert warn + 6 tabs + 2 cột (trái bảng Quyền hiệu lực, phải aside 320px Thông tin & Đang sở hữu).
4. **Form: 412 và 422**: Dialog `600px` phủ trên DetailPage với hộp xung đột 412 (bảng so sánh 3 cột + nút "Tải bản mới nhất") và lỗi 422 gắn đúng trường + ghi chú `pointer`.
5. **Wizard nhập CSV**: AppShell + Breadcrumb + Header + tải file mẫu + Stepper 4 bước ngang + thẻ file + 4 thẻ thống kê + bảng lỗi + thanh hành động cuối.
6. **Cài đặt cá nhân**: AppShell + Breadcrumb + H1 + 2 cột (nav trái `200px` 6 mục + nội dung phải `max-width: 880px` với alert info & các card section).
7. **Trạng thái dữ liệu**: Lưới 3x2 (Đang tải skeleton, Rỗng lần đầu, Rỗng do lọc, Lỗi kèm `req ...` copy, Không có quyền, Nút bị khoá kèm lý do `aria-describedby`).
8. **Trang lỗi**: Lưới 3x2 thẻ `height: 300px` căn giữa (403, 404, 500 kèm copy `req ...`, Mất kết nối, 503 Bảo trì, Phiên hết hạn).

## 3. Cấu trúc AppShell & Thành phần dùng lại

### Topbar (`height: 56px`, nền `--wk-surface`, `border-bottom: 1px solid var(--wk-border)`)
- **Trái (`width: 224px`)**: Logo vuông `28x28` (`r-2`, nền `--wk-primary`, chữ `W` 700 14px) + tên app (`font-weight: 600`) + `EnvBadge` kiểu **viền 1px** (`font-size: 12px`, `font-weight: 600`, `letter-spacing: .04em`, `r-1`, `padding: 0 4px`, viền & chữ theo `--wk-env-*`).
- **Slot `topbar.context`**: `height: 32px`, `padding: 0 12px`, `r-2`.
- **Tìm nhanh (`flex: 0 1 360px`, `margin-left: auto`)**: `height: 32px`, nền `--wk-subtle`, viền `--wk-border`, `r-2`, icon kính lúp 16px, input `"Tìm người, nhóm, trang…"`, `<kbd>` `"Ctrl K"` (mono 12px, nền `--wk-surface`, viền `--wk-border`, `r-1`, `padding: 0 4px`).
- **Chuông thông báo**: nút ghost icon `36x36`, chấm tròn `8x8` `--wk-primary` có `box-shadow: 0 0 0 2px var(--wk-surface)`.
- **Menu người dùng**: avatar tròn `28x28` nền `--wk-primary-soft` chữ `--wk-primary` (2 ký tự viết tắt) + chevron down `14px`.

### Banner toàn cục (ngay dưới Topbar)
- Nền `--wk-warning-soft`, `border-bottom: 1px solid var(--wk-border)`, `padding: 8px 16px`, `gap: 12px`, icon cảnh báo `--wk-warning`, nội dung + link bên phải (`margin-left: auto`, `font-weight: 500`).

### Sidebar (`width: 240px`, nền `--wk-surface`, `border-right: 1px solid var(--wk-border)`, `padding: 16px 12px`)
- Nhóm **"Chính"**: `Tổng quan` (icon LayoutDashboard), slot `nav` của module.
- Nhóm **"Quản trị"** (`padding-top: 16px`): `Người dùng và nhóm`, `Phân quyền`, `Bảo mật`, `Hệ thống`.
- Item nav: `height: 32px`, `padding: 0 8px`, `gap: 12px`, `r-1`, `14px`; active: nền `--wk-primary-soft`, chữ & icon `--wk-primary`, `font-weight: 600`.
- Cuối sidebar (`margin-top: auto`): nút `Thu gọn` (icon PanelLeftClose).

### Thành phần chuẩn (`.btn`, `.card`, `.badge`, `.input`, `.alert`, `.tabs`, `.t`, `.kv`, `.sec-h`)
- **Button**: `height: 36px` (`sm: 28px`, login CTA `40px`), `padding: 0 12px`, `r-2` (`sm: r-1`), `14px` weight 500 (`primary`: weight 600 + `shadow-1`), `danger`: chữ `--wk-danger` nền surface viền border, `ghost`: trong suốt, `disabled`: `opacity: 0.55`.
- **Disabled reason**: hiển thị inline cạnh nút với `aria-describedby` + icon khoá/info 12px + chữ `12px` `--wk-muted`.
- **Badge**: `height: 22px`, `padding: 0 8px`, `border-radius: 11px`, `12px` weight 600, mềm (`b-ok/b-warn/b-err/b-pri/b-mut`), tuỳ chọn `.dot` `8x8`.
- **Status trong bảng**: chấm tròn `8x8` (`--wk-success` / `--wk-primary` / `--wk-warning` / `--wk-muted`) + nhãn chữ thường (không khung pill).
- **Input**: `height: 36px`, `padding: 0 12px`, `r-2`, `14px`; focus ring `0 0 0 3px var(--wk-primary-soft)`; error ring `0 0 0 3px var(--wk-danger-soft)` + dòng `.err` 12px weight 500 có icon cảnh báo 14px; readonly nền `--wk-subtle` có icon khoá.
- **Table (`.t`)**: bọc trong `.card` (`r-3`, `shadow-1`, `overflow: clip`), `thead th` `12px` weight 600 `--wk-muted` nền `--wk-subtle` padding `8px 12px`, `tbody td/th` padding `12px`, dòng được chọn nền `--wk-primary-soft`.
- **Tabs**: gạch chân `2px solid var(--wk-primary)` cho tab active, kèm `.cnt` (nền `--wk-subtle`, `r-2`, `padding: 0 8px`).
- **Bulk bar**: `padding: 4px 8px 4px 16px`, `r-2`, nền `--wk-surface`, `shadow-2`, hiển thị `"N đã chọn"` + vạch ngăn dọc `1x20` + nút ghost `h=28` + nút bỏ chọn bên phải.
- **Alert**: `padding: 12px 16px`, `r-2`, không viền (`warn/bad/info`), chữ `--wk-fg`, icon mang màu ngữ nghĩa.
- **CopyableValue**: `mono` `12px` `--wk-muted` + nút icon copy `24x24`.

## 4. Nhãn tiếng Việt chuẩn từ mockup
- Sidebar: `Chính`, `Tổng quan`, `Quản trị`, `Người dùng và nhóm`, `Phân quyền`, `Bảo mật`, `Hệ thống`, `Thu gọn`.
- Topbar: `Tìm người, nhóm, trang…`, `Ctrl K`, `Thông báo`, `Menu người dùng`.
- Login/MFA/Enroll: `Đăng nhập`, `Dùng tài khoản công ty hoặc email.`, `Quên mật khẩu?`, `Hiện`/`Ẩn`, `Email hoặc mật khẩu không đúng.`, `Xác thực hai bước`, `Dùng passkey`, `hoặc nhập mã 6 số`, `Mã từ ứng dụng xác thực`, `Sai 5 lần phải đăng nhập lại từ đầu.`, `Xác nhận`, `Dùng mã khôi phục`, `Quay lại đăng nhập`, `Bật xác thực hai bước`, `Bắt buộc ở lần đăng nhập đầu.`, `Mã 6 số để xác nhận`, `Xác nhận và xem mã khôi phục`, `Dùng passkey thay cho ứng dụng`.
- ListPage / IAM: `Mời người dùng`, `Xuất CSV`, `Người dùng`, `Nhóm`, `Service account`, `Tên hoặc email`, `Thêm bộ lọc`, `Bộ lọc đã lưu`, `Mật độ bảng`, `đã chọn`, `Trang trước`, `Trang sau`, `Hoạt động`, `Đã mời`, `Bị khoá`, `Vô hiệu hoá`.
- Form 412/422: `Người khác vừa sửa …`, `Trường`, `Bản của bạn`, `Bản mới nhất`, `Tải bản mới nhất`, `Giá trị bạn đã nhập vẫn giữ trong ô để chép lại.`, `Huỷ`, `Lưu`.
- Wizard: `Tải file mẫu`, `Tải file`, `Ánh xạ cột`, `Kiểm tra`, `Xác nhận`, `Đổi file`, `Tải file lỗi (CSV)`, `Quay lại`.
- Cài đặt cá nhân: `Hồ sơ`, `Bảo mật`, `Giao diện`, `Thông báo`, `Bộ lọc đã lưu`, `Token API`, `Mật khẩu`, `Đổi mật khẩu`, `Xác thực hai bước`, `Thêm passkey`, `Thêm ứng dụng xác thực`, `Chống phishing`, `Mã khôi phục`, `Tạo bộ mã mới`, `Phiên đăng nhập`, `Phiên này`, `Đăng xuất mọi phiên khác`, `Tài khoản SSO đã liên kết`.
- Trạng thái dữ liệu & Trang lỗi: `Không có kết quả phù hợp`, `Xoá bộ lọc`, `Thử lại`, `Thử ngay`, `Về trang chủ`, `Bạn không có quyền vào trang này`, `Không tìm thấy trang`, `Có lỗi xảy ra phía máy chủ`, `Mất kết nối tới máy chủ`, `Hệ thống đang bảo trì`, `Phiên đăng nhập đã hết hạn`, `Đăng nhập lại`.
