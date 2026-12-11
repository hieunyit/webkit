# I2c web: User, Profile, Hệ thống, 429, prefs
- User (pages/admin/users/**): UserLifecycle (:enable, :sendPasswordReset, :resendInvitation, :revokeInvitation, :anonymize 2 bước gõ lại email + If-Match; gắn vào menu UserActions),
  BatchInviteDialog (:batchInvite, nhập/xem trước/kết quả từng dòng, 422 theo /items/N), UserIdentitiesTab (GET identities, DELETE kèm If-Match "v<version>").
  Anonymize: spec chỉ có user:manage (không có quyền "privacy" riêng) => hiện khi có user:manage và user đã disabled.
- Profile (settings/ProfileExtras.tsx): lịch sử đăng nhập (tab Bảo mật), đổi email (POST /me/email-changes), tuỳ chọn thông báo theo loại (GET/PATCH), đổi tên bộ lọc (PATCH + If-Match theo version, thiếu thì `*`).
  /email/$token: đã gọi đúng POST /auth/email-change-confirmations {token}; thêm chặn gọi lặp (token dùng một lần) và hiện detail lỗi.
- Hệ thống (admin/system/**): mẫu email (GET/PUT theo locale, If-Match version, xem trước client-side trong iframe sandbox; spec không có endpoint preview), thông báo riêng tư (PUT), chi tiết job (GET /jobs/{id}), lịch sử nhập/xuất (list, :cancel import, tải export). Tab mới trong AdminSystemPage.
- 429 (webkit-core/src/api/client.ts): GET hoặc có Idempotency-Key => chờ Retry-After rồi gửi lại, tối đa 2 lần, tổng chờ <= 30s (retryOn429:false để tắt); hook onRateLimitWait -> toast "Đang chờ…" (createApp); onRateLimited chỉ gọi khi bỏ cuộc. Test api/rateLimit.test.ts (7).
- Prefs (webkit-core/src/prefs): server là nguồn chuẩn (GET /me/preferences, /me; PATCH /me/preferences cho theme/table_density/timezone, PATCH /me cho locale). PreferencesSync (trong createApp) áp giá trị server sau đăng nhập; usePreferenceActions lưu lên server, lỗi thì hoàn lại. localStorage (wk.theme/density/locale/timezone) chỉ là cache vẽ ngay (ThemeProvider, createWebkitI18n, useUserTimeZone). Test prefs/userPrefs.test.tsx (4).
- i18n: webkit-app/src/i18n/i2c.{vi,en}.json (tiền tố i2c.*), nạp trong createApp, thêm vào check-i18n.
- Test: webkit-app/src/i2c.test.tsx (19). Kiểm: lint, typecheck, test 144 pass, build, check:i18n, budget 167,0/170 KB, knip.
- Lưu ý: `check:api` hiện báo schema.d.ts lệch yaml (do I1 sửa spec, không phải I2c); cần `npm run gen:api` sau khi I1 xong.
