# Tham chiếu SDK web

Bốn gói của frontend. Mỗi gói có một điểm vào `.` (`webkit-ui` có thêm `./styles.css`).

**Chưa publish.** Chưa gói nào có trên registry. Dùng chúng trong workspace `web/` của repo, hoặc trong dự án sinh bởi [`create-webkit-app`](../../getting-started.md) với `--webkit-path`.

## Tra theo việc

| Việc cần làm | Trang |
|---|---|
| Gọi API, xử lý lỗi, upload, tải file | [Client API và lỗi](core-api.md) |
| Phiên đăng nhập, quyền, theme, ngôn ngữ, tuỳ chọn người dùng | [Phiên, quyền và tuỳ chọn](core-session.md) |
| Khai báo module/plugin, route, menu, slot, thao tác hàng loạt | [Module, slot và bulk](core-modules.md) |
| Trang danh sách, chi tiết, form, hub, wizard | [Template trang và bố cục](ui-layout.md) |
| Bảng, trạng thái tải/rỗng/lỗi, hiển thị dữ liệu | [Hiển thị dữ liệu](ui-data.md) |
| Ô nhập, form, validate, upload, xung đột phiên bản | [Form](ui-forms.md) |
| Hộp thoại, toast, menu, tab, token giao diện | [Phản hồi, lớp phủ và token](ui-feedback.md) |
| Dựng app, URL state, trang lỗi, import/export | [webkit-app](webkit-app.md) |
| Test module không cần server | [webkit-testkit](webkit-testkit.md) |

## Gói nào chứa gì

| Gói | Phụ thuộc vào | Nội dung |
|---|---|---|
| [`@hieunyit/webkit-core`](../../../../web/packages/webkit-core/README.vi.md) | React | Logic không giao diện: client, phiên, quyền, module, i18n |
| [`@hieunyit/webkit-ui`](../../../../web/packages/webkit-ui/README.vi.md) | core | Component, template trang, form, CSS token |
| [`@hieunyit/webkit-app`](../../../../web/packages/webkit-app/README.vi.md) | core, ui | `createApp`, shell, trang lỗi, import/export |
| [`@hieunyit/webkit-testkit`](../../../../web/packages/webkit-testkit/README.vi.md) | core, app | `renderModule`, API giả |

Plugin thường chỉ import `core`, `ui` và `app`. `testkit` chỉ dùng trong file test.

## Danh sách export chính xác

Mỗi gói có một ảnh chụp bề mặt công khai trong [web/api-surface](../../../../web/api-surface/webkit-core.api.txt), gồm chữ ký đầy đủ. `npm run check:api-surface` làm CI đỏ khi mã và ảnh chụp lệch nhau. Khi trang tham chiếu và ảnh chụp khác nhau, ảnh chụp đúng.

Component có ví dụ chạy được trong Storybook: `cd web && npm run storybook` (cổng 6006). Mã story ở [web/packages/webkit-ui/src/stories](../../../../web/packages/webkit-ui/src/stories/GoldenPatterns.stories.tsx).
