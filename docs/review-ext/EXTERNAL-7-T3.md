# EXTERNAL-7 mục 5: kết quả kiểm chứng của T3

| Điểm | Kết luận | Bằng chứng | Cách sửa | Test |
|---|---|---|---|---|
| 5.2 route `public: true` bị đẩy về /login | SAI | webkit-core/src/modules/types.ts:36-42: `public: true` nghĩa là mọi người dùng ĐÃ đăng nhập | Không sửa | - |
| 5.1 màu thương hiệu bị CSP chặn | ĐÚNG | middleware.go DefaultStrictCSP `style-src 'self'`; ThemeContext cũ chèn `<style>` | setProperty/removeProperty trên `<html>` theo resolvedTheme; nền tối giữ token | e2e t3-csp.spec.ts #1 |
| 5.1 xem trước mẫu e-mail | ĐÚNG | srcdoc thừa kế CSP của trang nên mất mọi style | EmailPreviewFrame: tách style, áp qua CSSOM; sandbox chỉ có allow-same-origin, không script | t3-csp.spec.ts #3 |
| (T3 tự tìm) khoá cuộn nền của hộp thoại bị CSP chặn | ĐÚNG | react-remove-scroll-bar chèn `<style>` | quy tắc tĩnh `body[data-scroll-locked]` trong tokens.css. Trình duyệt vẫn ghi 1 dòng vi phạm mỗi lần mở hộp thoại | t3-csp.spec.ts #4 |
| 5.2 logout không xoá cache truy vấn, scope, meta | ĐÚNG | AuthContext cũ logout(); không có queryClient.clear() | clearAuth + onSessionClear (cancelQueries rồi clear); epoch bỏ câu trả lời về muộn, trả lại đúng CSRF | t3.auth: "đăng xuất xoá cache…", "câu trả lời về muộn…" |
| 5.2 đổi người dùng qua tab khác (T3 thêm) | ĐÚNG | app không đồng bộ phiên giữa các tab (không có BroadcastChannel/storage listener) | so id ở GET /me, khác thì dọn rồi tải lại. Không thêm kênh đồng bộ giữa các tab | t3.auth: "tab khác đăng nhập…" |
| 5.2 giữ status 'active' sau khi hết phiên | ĐÚNG | hook onUnauthenticated chỉ điều hướng | hook xoá trạng thái phiên; guard đưa về /session-expired, bấm Back không gọi API | t3.auth: "401 giữa chừng…" |
| 5.2 refreshSession 5xx/mạng đá về /login | ĐÚNG | AuthContext cũ: nhánh else cũng setStatus('unauthenticated') | chỉ 401/403 là hết phiên; lúc mở app hiện trang lỗi/bảo trì/mất mạng có nút thử lại (`sessionError`) | t3.auth: "mở app khi GET phiên lỗi…", "làm mới phiên lỗi 503…" |
| 5.2 nháy 403 lúc tải trang | ĐÃ SỬA (R3), T3 bổ sung | R3: cờ `fetched`, r3.flash.test.tsx | thêm: đổi scope không nháy 403; tải quyền lỗi 5xx hiện trang lỗi, không phải 403 | t3.auth: "đổi scope…", "tải quyền lỗi 500…" |
| 5.4 PluginCapabilities lệch Go, spec, giao diện | ĐÚNG | spec thiếu datasets, datasets_read; capabilities.tsx thiếu 5 loại | bổ sung; loại giao diện chưa biết vẫn hiện (nhạy cảm); thiếu loại là lỗi biên dịch; hash đổi vì trường ngoài năng lực không còn ghi "Không có khác biệt" | Go TestT_3_CapabilitiesMatchSpec; t3.capabilities.test.tsx |
| 5.4 AdminSystemPage: ngôn ngữ của banner | ĐÚNG | chỉ có một ô nhập, lưu làm mất hoặc giữ nhầm bản tiếng Anh | thêm ô tiếng Anh; banner không đổi thì không gửi trong PATCH | s1.settings.test.tsx, 3 ca TestT_3 |
| 5.5 create-webkit-app không chạy được ngay | ĐÚNG | thiếu proxy /api, script sinh type, hướng dẫn chạy; trang mẫu trống; `npx webkit-plugin` trỏ tới tên gói không phải của ta; CODEOWNERS ghi team không có thật | proxy cùng origin; chép gen-api.mjs và openapi-zod.mjs; Makefile (`env`, `db`, `migrate`, `admin`, `dev-*`); ListPage gọi API; `web/.npmrc`; gói có scope; `--owner` hoặc suy từ go module, không suy được thì để TODO | test.mjs: TestT_3_day_one_files, TestT_3_make_env |

Ghi chú 5.5: npm chưa publish nên thử bằng gói `npm pack` cục bộ (core, ui, app, create-webkit-app) và `replace` trong go.mod.
Dự án sinh ra đã cài, build web, `go vet`, `go build`, migrate, create-admin, chạy `serve` và `vite dev`; trình duyệt thật đi hết
lời mời, đăng ký TOTP, vào trang danh sách của module, tải lại trang vẫn còn phiên. `make db` (docker compose) chưa chạy: dùng DB webkit_t3.

Sửa kèm: lazyBundles tải lại vô hạn khi chunk hỏng (t3.lazyBundles.test.tsx); bỏ 6 mã lỗi không dùng khỏi `ERROR_CODES`.
