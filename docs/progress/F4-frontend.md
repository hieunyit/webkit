# F4 frontend (web/**)
Đã làm (test: web/packages/webkit-app/src/f4.test.tsx, dataio/dataio.test.tsx, webkit-core/src/timezone.test.tsx):
- UI-06 scope + page_token trên URL: `useScopeUrlSync` (đồng bộ 2 chiều AuthContext.scope <-> ?scope=, gắn trong ShellLayout),
  `useUrlPagination` + khoá `page_token`; `useUrlState.set` tự xoá page_token khi đổi filter. ResourceList dùng thật.
- UI-02 trang kích hoạt lại `/reactivate/$token` (ReactivatePage, POST /auth/password-resets -> 201 -> /login/enroll).
- UI-08 trang 500 (router errorComponent + defaultErrorComponent), trang offline (online/offline events),
  `reportClientError` gọi từ error boundary, window.onerror, unhandledrejection (dedupe 5s, bỏ query string).
- UI-03/CSV-01 `ImportWizard` (tải file, ghép cột tự động/thủ công, xem trước, POST /imports, poll, commit If-Match, kết quả)
  và `ExportDialog` (POST /exports, poll, tải /exports/{id}/file qua `api.downloadBlob`). ResourceList dùng cả hai.
- Múi giờ: `resolveTimeZone`, `useUserTimeZone`, `useFormatDateTime` (preferences.timezone > user.timezone > trình duyệt);
  `formatDateTime`/`RelativeTime` dùng chung; chọn múi giờ ở Cài đặt > Giao diện.
- i18n vi+en cho mọi chuỗi mới (core: auth.reactivate*, settings.timezone*, dataio.*; inventory: resources.*).
Kiểm: npm run lint / typecheck / test (53 pass) / check:i18n / check:budget (157.6 KB) đều pass.
Còn lại: trang phiên hết hạn chưa gắn; các mục MP khác (UI-01 sidebar localStorage, UI-05, UI-07 chặn điều hướng, UI-10 axe/e2e CI);
  trang quản trị (sửa user, mở khoá, reset MFA, CRUD SSO, token SCIM); ImportWizard chưa có chọn `params` theo loại.
