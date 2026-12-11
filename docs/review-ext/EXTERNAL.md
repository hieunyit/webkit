# Đánh giá bên ngoài (do người dùng cung cấp, 2026-12-11) — CẦN XÁC MINH

## 1. Blockers sử dụng thực tế
### Backend wiring
- W1 SSO không nạp provider từ YAML: go/platform/config/config.go:153-160 parse sso.providers dạng list ([]SSOProviderConfig), nhưng go/core/sso/config.go:46-57 bỏ qua và đọc map sso.provider_ids → 0 provider.
- W2 Privacy Notice gate chưa gắn: RequireNoticeMiddleware() ở go/core/privacy/privacy.go:176-208 không được đăng ký trong go/webkit/serve.go:48-75.
- W3 Log redaction (SEC-11) chưa nối: go/webkit/app.go:55 dùng slog.NewJSONHandler thô thay vì platform/log.New(), bỏ qua che PII và observability.log_level.
- W4 Idempotency hỏng: go/platform/idempotency/idempotency.go:222-236 huỷ record với mọi response Cache-Control: no-store (/imports, /exports, /settings, :anonymize đều no-store); giới hạn body 1 MB làm lỗi upload CSV > 1 MB.
- W5 Graceful shutdown không đợi worker: go/webkit/app.go:179-214 đóng HTTP rồi đóng DB pool mà không đợi goroutine module.Runner (job/event).
- W6 Query trên tx đã abort sau 23505: go/core/rbac/handlers.go:201, go/core/iam/users.go:304, go/core/iam/groups.go:105, examples/inventory/store.go:98-105 vẫn query trên pgx.Tx đã abort → mất conflicting_id.
### Frontend
- F1 Đăng ký MFA không vẽ QR thật: web/packages/webkit-app/src/pages/auth/EnrollMfaPage.tsx:80-86 chỉ ô nét đứt "Mã QR" thay vì render otpauth_uri.
- F2 WebAuthn hỏng: web/packages/webkit-app/src/pages/auth/MfaPage.tsx:51-58 không decode base64url trước navigator.credentials.get và JSON.stringify trực tiếp PublicKeyCredential (thành {}).
- F3 Route guard lệch sidebar: AppShell.tsx:173-175 hiện link theo danh sách quyền (group:manage/member:manage) nhưng createApp.tsx:469-489 guard chỉ 1 quyền (user:manage, role:manage, audit:read) → 403 oan.
- F4 Bộ lọc Users không gọi lại API: AdminIamPage.tsx:145 thiếu status, groupId trong queryKey.
- F5 Tạo Personal API Token vô dụng: PersonalSettingsPage.tsx:703-709 hardcode permissions: [], không có UI chọn quyền.
- F6 Export CSV Users & Audit không tải file: AdminIamPage.tsx:551, audit/AuditSection.tsx:134-137 gọi API rồi bỏ qua kết quả; nút Test Email (AdminSystemPage.tsx:170) hardcode admin@example.com.
- F7 Không responsive/mobile: AppShell.tsx:377-382 sidebar cố định, không drawer; bảng Users/Groups/Roles/Audit/Jobs/Inbox chưa nối phân trang server.
### Repo/CI/test
- R1 CI trigger main nhưng nhánh là master; binary .orch/h3/hashpw & .orch/h3/tokens.env bị track. (đã xử lý bởi người điều phối — kiểm lại)
- R2 E2E 100% mock (web/e2e/playwright.config.ts:20 vite preview + web/e2e/lib/mockApi.ts); không có E2E thật browser→Go→Postgres. knip fail do i18next chưa khai trong webkit-app/package.json (src/i18n/lazyBundles.tsx:2).
- R3 Alert WebkitAuditOutboxBacklog cho metric không tồn tại; WebkitJobQueueBacklog không sum theo pod/module. (outbox đã gỡ — kiểm lại)

## 2. Bảo mật
- C1 CRITICAL: POST /roles & PATCH /roles/{id} (go/core/rbac/handlers.go:166-366) không kiểm người gọi có các quyền đang gán vào role, không chặn sửa role của chính mình, không chặn thêm is_global_only vào role có scoped binding → role:manage tự cấp toàn quyền.
- H1 HIGH: POST /sso-group-mappings (go/core/sso/admin.go:102-147) chỉ kiểm super_admin, bỏ qua checkGroupGrantable → map IdP group mình tham gia vào nhóm đặc quyền.
- H2 HIGH: system:manage đổi core.smtp.host → mọi email chứa link reset/mời/reset MFA gửi sang SMTP của kẻ tấn công; không chặn IP nội bộ (SSRF); ValidateLinks (SEC-26) không chạy trên smtpSender; PUT /email-templates không đòi elevated & không audit. (go/core/notify/notify.go:73-88, 568-581; go/core/notify/http.go:265-316)
- H3 HIGH: PATCH /groups/{id}/members/{user_id} (go/core/iam/groups.go:431-481) không gọi checkGroupGrantable và cho cập nhật dòng đã hết hạn → gia hạn thành viên tạm trong nhóm đặc quyền thành vĩnh viễn.
- M1: X-Forwarded-For dùng r.Header.Get (chỉ header đầu) thay vì nối r.Header.Values → giả mạo IP (go/core/auth/middleware.go:59-90, go/platform/middleware/middleware.go:61-96).
- M2/M3: member:manage toàn cục gỡ được super_admin qua DELETE /role-bindings/{id} không cần elevated (go/core/rbac/handlers.go:838-909); user:manage gọi handleResetMFA xoá mật khẩu+MFA+phiên của cả super admin cuối (go/core/iam/users.go:979-1033).
- M4: SCIM thiếu cột source: token SCIM vẫn khoá/đổi email user local (admin khác), thêm thành viên vào nhóm có audit:read/audit:export, sửa user đã anonymize (go/core/sso/scim.go:240-295).
- M5: sso.confirmLink (go/core/sso/sso.go:442-523) không gọi MFAGate & không kiểm status == active.
- M6: dataio :commit (go/core/dataio/http.go:411-506) không kiểm lại quyền/thu hồi token lúc commit.
- M7: handleAnonymizeUser (go/core/privacy/privacy.go:480-562) không xoá credentials/mfa_factors; :enable không kiểm anonymized_at IS NULL.
- M8: Helm mặc định audit.tamper_evidence: none (deploy/helm/webkit/values.yaml:252).
- M9: ILIKE không escape %/_ (go/core/iam/users.go:60-82) → vượt ngưỡng 3 ký tự IAM-10 bằng q=%%%.

## 3. Scaling / DX
- S1 Audit hash-chain: LockChainHead (SELECT ... FOR UPDATE 1 dòng toàn hệ thống) trong mọi tx ghi (go/core/audit/audit.go:481-503); VerifyChain (audit.go:532-537) nạp toàn bộ lịch sử vào RAM.
- S2 Job worker đơn luồng (go/core/jobs/jobs.go:566-609), không recover() (panic sập server), không gia hạn lease (job > 5 phút chạy trùng), UPDATE thu hồi lease mỗi 500 ms/pod khi nhàn rỗi.
- S3 Export nối bytea file_data = file_data || chunk (go/core/dataio/queries/dataio.sql:43-44) → khuếch đại ghi O(N²); không có object storage.
- S4 Rate limit Search/DataIO/SSO/API và BulkReadAlert dùng NewMemoryLimiter theo pod (go/webkit/serve.go:60-71) dù đã có PGLimiter; SyncPermissions (go/core/rbac/service.go:303-328) xoá-chèn lại quyền trên mọi pod khi rolling deploy.
- S5 Single-tenant (không tenant_id) — thông tin, không phải lỗi.
- D1 Boilerplate module lớn; module.Deps thiếu pagination.Codec; ScopeProvider thiếu BatchGet (N+1 trong rbac); thiếu hook Close(ctx); thiếu PersonalDataProvider/AnonymizeProvider.
- D2 web/scripts/gen-api.mjs:9-10 chỉ sinh type cho core; thiếu createTypedClient<ModulePaths> cho module.
- D3 Bundle shell 167.02/170 KB.
- D4 Slot render toàn bộ entry cùng lúc cho tab slot (user.detail.tabs, settings.personal.tabs); ICON_MAP trong AppShell khoá 7 icon; routeDef.title không dùng cho breadcrumb; examples/inventory/web là stub return null.
- D5 tools/create-webkit-app/index.mjs:177: tên migration sai 18 chữ số (2026121202612010000_init.sql), pin zod ^3.24.1 xung đột zod v4, thiếu secrets.migrateSecret trong deploy/values.yaml.

## 4. Bổ sung từ phần đánh giá thứ 3 (mục mới, chưa có ở trên)
- X1 Thiếu giao tiếp đồng bộ giữa các module nghiệp vụ: module.Deps (go/module/deps.go:34-47) khoá cứng dịch vụ lõi, không có service registry/DI.
- X2 ImportKind (go/module/ext.go:77-84) không nhận mode (upsert), scope, params.
- X3 module.Router không gắn được middleware riêng theo route, không bỏ được timeout cứng 30s (go/webkit/serve.go:44) → khó làm SSE/WebSocket/upload hay export đồng bộ dài.
- X4 Config.Section.Decode (go/platform/config/config.go:577-596) chỉ duyệt key đã khai trong YAML → WEBKIT_MODULES_<TEN>_* không có placeholder sẽ bị bỏ sót.
- X5 OpenAPI của module không được gộp vào /api/docs; /api/docs chỉ là trang placeholder 4 dòng (go/core/system/system.go:368-381).
- X6 examples/inventory/handlers.go:56-67: route POST Scoped phải đọc rồi nạp lại r.Body trước handler, dễ vỡ khi copy.
- X7 registerModuleI18n (web/packages/webkit-app/src/createApp.tsx:206) bất đồng bộ, không qua Suspense → nháy key thô; route trùng giữa các module chỉ phát hiện lúc runtime.
- X8 Bề mặt public API Go quá rộng: 12 core package export mọi thứ (chỉ auth/internal là kín).
- X9 Thiếu README gốc, changesets/CHANGELOG, ma trận tương thích; chưa có pipeline publish npm hay Helm OCI.
- X10 Lệch tài liệu: docs/runbook.md:135 còn nói về alert outbox; SECURITY-REVIEW đánh dấu đã sửa nhưng còn nhánh phụ lọt (H1/H2/H3 mới).
- X11 go/migrations/guard.go:33 bỏ qua khối $$...$$ trước khi kiểm regex → `DO $$ ALTER TABLE core.users ... $$` hoặc DML `DELETE FROM core.users` trong migration của module lọt qua guard.
