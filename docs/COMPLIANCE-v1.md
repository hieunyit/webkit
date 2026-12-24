# Báo cáo tuân thủ thiết kế webkit 1.0 (C1)

- Ngày kiểm: 2026-12-11.
- Đối chiếu với `docs/archive/spec-2026-12-12.txt` (bản lưu trữ lúc kiểm; nguồn hiện hành là `docs/spec.md`): dòng 1–1209 là chuẩn khung, từ 1210 là tab Chuẩn API.
- Đây là kiểm toán **chỉ đọc**. Kết luận dựa trên code thật (grep, đọc file), kèm:
  - chạy `eslint`, `check-i18n` ở `web/`;
  - chạy Spectral trên `api/core.openapi.yaml`;
  - trích route tĩnh từ các lệnh `r.GET/POST/...` trong `go/core`.
- Các báo cáo `docs/internal/progress/*.md` chỉ dùng để định hướng, không dùng làm bằng chứng.
- Không chạy `server routes`, vì `app.Start(ctx, true)` sẽ migrate DB. Hành vi lúc chạy ghi rõ "chưa xác minh runtime".
- Ký hiệu: **Đ** = Đạt, **MP** = Một phần, **T** = Thiếu, **S** = Sai, **CXM** = chưa xác minh.
- Vùng đang có agent khác sửa (chỉ đánh giá thiết kế, chưa kết luận cuối):
  - **B5** (web/): ô OTP 6 ô, passkey UI, wizard CSV, xử lý 412, breadcrumb.
  - **B6**: nâng Go và vá dependency. `go.mod` hiện ghi `go 1.26.0`, Dockerfile dùng `golang:1.26-alpine`.

---

## (a) Tóm tắt điểm tuân thủ

| Mục spec | Đ | MP | T | S | Ghi chú |
|---|---|---|---|---|---|
| 2. Kiến trúc & công nghệ | 14 | 2 | 4 | 1 | Thiếu sqlc, oapi-codegen, openapi-typescript, shadcn/Radix. create-webkit-app sinh dự án không biên dịch được |
| 3. Danh mục tính năng (97 mã + UI-01..10) | 53 | 45 | 3 | 6 | Nhiều khoá yaml không có tác dụng. AUD-05 sai. Ma trận vai trò sai |
| 4. Hợp đồng module (4.1 + 4.2) | 10 | 6 | 0 | 2 | |
| 5. Chuẩn giao diện | 17 | 14 | 2 | 0 | Trạng thái lọc/trang không nằm trên URL. Thiếu axe/e2e |
| 6. Bảo mật SEC-01..30 | 9 | 11 | 4 | 3 | 3 mục CXM (hạ tầng) |
| 7. Dữ liệu & migration | 5 | 3 | 1 | 1 | |
| 8. Cấu hình | 2 | 1 | 0 | 1 | |
| 9. Chất lượng, CI, vận hành | 4 | 4 | 5 | 0 | |
| 10. Phiên bản & quản trị | 1 | 1 | 4 | 0 | |
| Tab Chuẩn API | 31 | 21 | 10 | 7 | |
| 11. Checklist (26 dòng) | 4 | 16 | 2 | 3 | 1 dòng CXM |
| **Tổng (333 hạng mục)** | **150 (45%)** | **124 (37%)** | **35 (11%)** | **24 (7%)** | Điểm có trọng số (Đ = 1, MP = 0,5): **≈ 64%** |

Nhận xét chung:
- Hợp đồng module Go, chuỗi middleware, xác thực/MFA/SSO, IAM, job/outbox, CI bảo mật và Helm được làm khá tốt.
- Điểm yếu nằm ở bốn nhóm:
  - **Quản lý quyền DB và partition audit** (SEC-14, AUD-05).
  - **Cấu hình**: khoá trong webkit.yaml bị bỏ qua.
  - **Tính nhất quán API**: If-Match, phân trang, mã lỗi.
  - **Đóng gói khung cho dự án thật**: create-webkit-app và wiring lõi.

---

## (b) Danh sách vi phạm theo mức độ

### B.1 Vi phạm PHẢI / KHÔNG ĐƯỢC

| # | Mã/mục spec | Mô tả | Bằng chứng | Đề xuất sửa |
|---|---|---|---|---|
| 1 | SEC-14, AUD-05 (318), 7.3 (915-917) | Không có GRANT/REVOKE và không có role `webkit_privacy`; app không bị tách khỏi quyền DDL. Job audit retention chạy `DROP TABLE` bằng pool của app trong hàng đợi job. `EnsurePartition` không được gọi ở đâu, nên mọi bản ghi rơi vào partition DEFAULT và retention không xoá được gì. Không có CronJob `webkit partitions` | `go/migrations/core/*.sql` (grep GRANT: 0 kết quả); `go/core/audit/audit.go:500-511, 513-560, 600-610`; `go/core/privacy/privacy.go:79,97`; `deploy/helm/webkit/templates/` (không có cronjob) | Thêm migration tạo role `webkit_app` (chỉ DML, INSERT/SELECT trên audit_*) và `webkit_privacy`. Chuyển tạo/tách partition sang lệnh `server partitions` chạy bằng CronJob Helm với `WEBKIT_DB_MIGRATE_URL`. Bỏ DROP khỏi job của app |
| 2 | §1 (113-114), 4.1 main.go (668) | Wiring lõi (UseCore 13 component, middleware, mount) chỉ nằm trong `cmd/server/main.go` (package main), nên dự án muốn có lõi phải chép mã khung. `main.go` do create-webkit-app sinh ra không biên dịch được: gọi `app.Run(ctx)` trong khi `Run()` không nhận tham số; `Migrate` chạy khi chưa `Connect`; không gọi UseCore; `go 1.23`. Không có `webkit.MustLoadConfig` | `tools/create-webkit-app/index.mjs:91-125`; `go/webkit/app.go:89`; `cmd/server/main.go:128-237` | Đưa wiring vào `webkit.New(cfg)` (tự UseCore và middleware chuẩn) cùng `webkit.MustLoadConfig()`. Sửa template. Thêm bước CI `go build` cho dự án sinh ra (đúng tinh thần examples/hello, 10.4) |
| 3 | 8.1, §3 cột Bật/tắt | Nhiều khoá webkit.yaml không có tác dụng: `features.csv_import`, `features.inbox`, `features.saved_filters`, `privacy.notice`, `audit.retention_months`, `audit.forward`, `audit.tamper_evidence`, `policies.session_idle`, `policies.session_absolute`, `policies.*_token_max_days`. Các module này đọc `modules.<tên>.*` hoặc dùng hằng số. Với `policies.mfa_required` và `policies.inactive_lock_days`, giá trị yaml luôn bị mặc định của setting đè | `go/platform/config/config.go:487-488` (Section = `modules.<tên>.`); `dataio.go:682`; `notify.go:536`; `search.go:316`; `privacy.go:309`; `audit.go:656-664`; `auth/component.go:74-75`; `auth/service.go:145-153`; `iam/service.go:280-290`; `settings.go:63-83` | Truyền `*config.Config` toàn cục cho component lõi. Dùng khoá spec làm giá trị khởi tạo của setting. Thêm test "khoá yaml X ⇒ hành vi Y" cho từng khoá ở 8.1 |
| 4 | RBAC-03 + ma trận (252-296) | Auditor **không có** `audit:read`: audit đăng ký DefaultRoles=`admin` (được map thành Owner) và đè bản fallback Owner+Auditor. `audit:export` đã đăng ký nhưng không chỗ nào kiểm; export audit chỉ cần `audit:read` | `go/core/audit/audit.go:579-584`; `go/core/rbac/service.go:235-243, 337-341`; `go/module/module.go:47-52` (`RoleAdmin` không có trong spec); `audit/http.go:547` | `DefaultRoles: owner, auditor` cho audit:read và `auditor` cho audit:export. Kiểm `audit:export` trên export audit. Bỏ `RoleAdmin`, thay bằng Owner/Auditor |
| 5 | Chuẩn API 5.1 (1461, 1372, 1301) | Không kiểm If-Match ở khoảng 15 thao tác: users `:lock/:unlock/:disable/:enable/:resetMfa/:resendInvitation/:revokeInvitation/:anonymize`, SA `:disable/:enable`, DELETE groups/roles/role-bindings, PATCH/DELETE group members. OpenAPI vẫn khai 412/428 cho các route này, và Spectral bị né bằng `x-no-if-match` (30 chỗ) | `iam/users.go`, `iam/groups.go:277`, `rbac/handlers.go:505,1060`; `api/spectral/checkOperationRules.js:15-20` | Dùng `platform/etag` chung, gọi `checkIfMatch` trong mọi custom method và DELETE. Gỡ dần `x-no-if-match` |
| 6 | Chuẩn API 6.2 (1588, 1603) | Mã 412/428 do iam, rbac, me trả là `precondition_failed` / `precondition_required`, không có trong catalog (catalog yêu cầu `etag_mismatch` / `if_match_required`) | `rbac/pagination.go:98-101`; `rbac/handlers.go:473,1038`; `iam/groups.go:254`; `iam/service.go:405-408`; `me.go:114-117` | Dùng `apierr.EtagMismatch()` / `IfMatchRequired()`. Xoá alias |
| 7 | Chuẩn API 4 (1414, 1421) | Không phải mọi danh sách đều phân trang bằng token: `/imports`, `/exports`, `/imports/{id}/rows`, `/me/sessions` (LIMIT 200), `/me/api-tokens`, `/sso-*`, `/scim-tokens`… iam và rbac dùng offset. Spectral bị né bằng `x-singleton` (21 chỗ). Gói `platform/pagination`, `platform/query` và `longop` lõi không dùng | `dataio/http.go:313-321`; `me.go:426`; `rbac/pagination.go:26-46`; `iam/service.go:459` | Chuyển mọi danh sách lõi sang `platform/pagination` (keyset + HMAC) và `platform/query` |
| 8 | Chuẩn API 6 (1481, 1510) | Router chi không gắn NotFound/MethodNotAllowed, nên route lạ trả 404/405 dạng text/plain và không có Allow. Mã `method_not_allowed` không bao giờ được phát (CXM runtime) | `go/webkit/build.go:122-137`; `httpx.MethodNotAllowedHandler` không được gắn | Thêm `api.NotFound(...)` và `api.MethodNotAllowed(...)` trả problem+json |
| 9 | Chuẩn API 1.3 (1297) | Trường lạ hoặc chỉ đọc trả **400 invalid_request** thay vì **422** `unknown_field`/`read_only_field` | `go/platform/httpx/httpx.go:87-90`; `iam/service.go:419-421`; `me.go:81-84` | Ánh xạ lỗi `DisallowUnknownFields` sang 422 kèm pointer |
| 10 | SEC-06, SEC-18 (không nới được) | Setting runtime `core.smtp` chứa `password` (lưu trong DB) và cho `tls_mode: none`, tức tắt STARTTLS được. Không ép `sslmode=verify-full` cho Postgres | `go/core/settings/settings.go:286-287`; `go/core/notify/notify.go:50,75` | Mật khẩu SMTP chỉ lấy từ `WEBKIT_SMTP_URL`. Bỏ `none`, chỉ cho phép khi `deploy_env=dev`. Validate `sslmode` của DB URL khi `deploy_env=production` |
| 11 | AUD-07, SEC-06 | Khoá HMAC của pii_digest mặc định là hằng `"webkit-audit-default-hmac-key"` trong code. Khoá thật đọc từ yaml `modules.audit.hmac_key`, và tên này lọt qua `isSecretKey` | `audit.go:262-267, 659-664`; `config.go:591-606` | Thêm `WEBKIT_KEYS_AUDIT_HMAC` vào danh sách env bí mật. Từ chối khởi động khi thiếu khoá và `tamper_evidence ≠ none` |
| 12 | SEC-02, SEC-21 | Header bảo mật (CSP, frame-ancestors, COOP, CORP, Permissions-Policy) chỉ áp cho `/api/v1`. SPA `index.html` (mount ở root) không có CSP | `go/webkit/build.go:122-135` (root không dùng `a.mws`); `cmd/server/main.go:239-257` | Bọc root router bằng `SecurityHeaders` (CSP chặt) |
| 13 | AUD-02, AUD-03, AUD-06, CSV-04 | Không audit đăng nhập thất bại, sai MFA hay ghi bị từ chối quyền (result luôn `success`). `user_agent`, `scope_ref`, `batch_id` không bao giờ được ghi, nên lọc audit theo phạm vi và audit theo lô không dùng được | `auth/login.go:86-91`; `audit.go:54-61,309,343,349`; `module/deps.go:100-107` (AuditEntry không có scope); `dataio.go:315,337-347` | Ghi audit (tx riêng) cho thất bại và từ chối. Middleware gắn UA vào ctx. Thêm `Scope` vào AuditEntry. Dùng ctx key của audit cho batch |
| 14 | RBAC-06, SEC-09, API 1458 | Không có `hidden_count` ở đâu cả. Danh sách service account lọc trong Go, không lọc trong SQL | grep `hidden_count`: 0 kết quả; `iam/service_accounts.go:573-580` | Thêm điều kiện quyền vào SQL và đếm phần bị ẩn |
| 15 | AUTH-03 (132) | Bloom filter chỉ có 206 mật khẩu thay vì khoảng 1 triệu. Setting `core.password_policy` không được auth đọc | `go/core/auth/common_passwords.txt` (206 dòng); `auth/service.go:81-83` | Nhúng danh sách ~1 triệu (SecLists/HIBP top). Đọc policy từ setting |
| 16 | AUTH-08, SEC-04 (152) | Các bước đăng nhập (`/auth/sessions`, password-reset, invitation…) được miễn token CSRF và nhận request thiếu Origin | `auth/middleware.go:95-117` | Phát CSRF token tiền phiên (cookie và header). Bắt buộc có Origin cho request ghi |
| 17 | SET-03 (423) | Cảnh báo cấu hình nới lỏng dựa trên khoá runtime không dùng. Tắt MFA thật thì không có cảnh báo; `inactive_lock_days=0` cũng không có | `settings.go:96-150` | Dựa cảnh báo trên cấu hình hiệu lực thật |
| 18 | SSO-11 (596) | Không audit hay cảnh báo khi tài khoản khẩn cấp đăng nhập local; chỉ ghi khi đăng nhập qua SSO | `sso.go:388-389`; `login.go:96-98` | Audit `sso.break_glass` và gửi thông báo super admin trên đường đăng nhập local |
| 19 | §5.1 (694) | Ngữ cảnh, lọc, sắp xếp, trang không nằm trên URL (dùng `useState`) | `web/apps/demo/.../ResourceList.tsx:48-50`; `webkit-app/src/pages/admin/AdminIamPage.tsx:87` | Dùng `validateSearch`/`useSearch` của TanStack Router trong ListPage |
| 20 | §4.2 (677-678) | Quyền ở route và nav là optional, không có kiểm tra (demo `/showcase` không khai quyền). eslint-boundaries lọt import chéo không đuôi (thiếu resolver TS) và import tương đối vào `packages/*/src`. `examples/` không được lint | `webkit-core/src/modules/types.ts:24,33`; `apps/demo/src/modules/inventory/index.ts:12-15`; `web/eslint.config.js` | Bắt buộc `permission` (hoặc `public: true`). Thêm `eslint-import-resolver-typescript`. Lint cả `examples/` |
| 21 | §5.4 (724) | Thao tác hàng loạt "Vô hiệu hoá" chỉ xử lý dòng đầu, nên số lượng trong xác nhận sai | `AdminIamPage.tsx:340-342` | Duyệt toàn bộ `rows` |
| 22 | Chuẩn API 7 (1642-1655) | Không gắn rate limit cho `/search`, `/imports`, `/exports`, `/client-errors`. Không có cảnh báo khi đọc quá 20k bản ghi/giờ. Backchannel logout không kiểm dải IP của IdP | `cmd/server/main.go:195` (chỉ có RegularAPIRule); `ratelimit.go:281-290`; `sso.go:550`; `system.go:190-224` | Gắn các rule đã viết sẵn. Thêm allowlist CIDR của IdP |
| 23 | Chuẩn API 1.2 (1276), 5.3 (1475) | 201/202 thiếu Location: `/auth/sessions`, password-resets, invitation-acceptances, `users:batchInvite`, password-reset-requests, `/me/email-changes`, `:sendPasswordReset`, `settings:testEmail` | `auth/handlers.go:104-107,125,275,297,311`; `iam/users.go:546,1196`; `me.go:215`; `settings.go:525` | Trả Location, hoặc ghi ngoại lệ có chủ đích vào spec |
| 24 | Chuẩn API 5.2 (1472) | Idempotency-Key cho `POST /imports` hỏng với file lớn hơn 1 MB: middleware đọc body tối đa 1 MB (CXM runtime) | `go/platform/idempotency/idempotency.go:270-283`; `httpx.go:19` | Băm body theo stream với giới hạn bằng giới hạn upload |
| 25 | §2 (50, 112), PLT-07 | Không dùng sqlc (SQL viết tay, có tham số), không oapi-codegen, không openapi-typescript (`api/types.ts` viết tay), zod không sinh từ OpenAPI, không shadcn/Radix. Không có ADR cho các lệch này | `go.mod`; `web/packages/webkit-core/src/api/types.ts`; `web/packages/webkit-ui/src/components/primitives.tsx` | Viết ADR, hoặc chuyển sang công cụ chuẩn |
| 26 | 7.3 (913) | Tên migration lõi dạng `00001_init.sql`, không theo `YYYYMMDDHHMM_mo_ta.sql`. Migration module không bị giới hạn trong schema của mình (không đặt search_path, không kiểm) | `go/migrations/core/`; `go/migrations/up.go:14-37` | Đổi tên ở major kế tiếp, hoặc ghi ngoại lệ. Đặt `search_path` và kiểm schema trong file migration module |
| 27 | SEC-20 (840) | `http.Server` chỉ đặt `ReadHeaderTimeout`. `ReadTimeout`/`WriteTimeout` 30 giây có trong config nhưng không dùng (đã có timeout ctx 30 giây qua middleware) | `go/webkit/app.go:157` | Gán `cfg.HTTP.ReadTimeout` và `WriteTimeout` |
| 28 | SEC-27, SEC-29, SEC-30 | Không có cảnh báo SIEM cho gán super admin, dùng break-glass, tắt MFA, xuất bất thường. Không có DAST (ZAP). Không có runbook, README, `/.well-known/security.txt` | `deploy/helm/webkit/templates/prometheusrule.yaml:15-49`; `.github/workflows/ci.yml` | Bổ sung |
| 29 | §9.1 (1071-1099), 10.4 | Không có testkit, không có test quyền sinh từ x-permission. Schemathesis chỉ nạp spec. Không có `web/playwright.config.ts` nên bước e2e/axe bị bỏ qua. Không có Storybook. Không có `examples/hello` | `ci.yml:160-172`; `ls web/` | Bổ sung |
| 30 | OPS-01 | `/metrics`, `/healthz`, `/readyz` lộ qua ingress path `/` | `cmd/server/main.go:208-210`; `values.yaml:51-53` | Tách port metrics, hoặc chặn ở ingress |
| 31 | PRIV-06 (637) | Chốt chặn production của `anonymize-copy` so sánh `deploy_env == "prod"`, trong khi mặc định là `"production"` | `cmd/server/main.go:331` | So sánh với `production` |
| 32 | OPS-07, OPS-08, OPS-09 | Không có backup, PITR, SLO hay error budget | Không tìm thấy | Bổ sung chart hoặc runbook |

### B.2 Vi phạm NÊN và lệch nhẹ

- **UI-06 / 5.6**:
  - Prefs bảng chỉ lưu `localStorage` (`DataTable.tsx:77-92`), không lưu theo user.
  - Không có trang nào phân trang server.
  - Xuất CSV không tải file về (`AdminIamPage.tsx:352`, `AdminSecurityPage.tsx:97-102`).
- **UI-08**:
  - 429 mặc định không tự gửi lại (`client.ts:280-290`).
  - 503 chỉ được xử lý trong shell.
  - Trang 500, mất kết nối, phiên hết hạn đã định nghĩa nhưng không được gắn (`ErrorPages.tsx:115,153,205`).
  - `reportClientError` không có nơi gọi (`client.ts:378`).
- **5.4**: giờ hiển thị theo trình duyệt, không theo `user.timezone` (`primitives.tsx:591-616`).
- **5.5**: kiểm tương phản AA chạy lúc runtime chứ không lúc build (`ThemeContext.tsx:59-66`). Có 3 mức bóng, spec ghi 2.
- **5.1**: `EnvBadge` ép môi trường lạ thành "DEV". Sidebar thu gọn lưu `localStorage`.
- **5.6**:
  - Dialog không bẫy focus (`primitives.tsx:423-485`).
  - Còn chuỗi cứng: `AppShell.tsx:432,537`, `PageTemplates.tsx:426`, `DataTable.tsx:164`, `client.ts:181`.
- **5.2**: thiếu trang kích hoạt lại. Trang quản trị thiếu thao tác:
  - sửa, mở khoá user, đặt lại MFA;
  - CRUD SSO provider;
  - tạo token SCIM;
  - thu hồi binding.
- **Chuẩn API**:
  - Accept-Language: `apierr.Register` ghi đè title tiếng Anh bằng tiếng Việt (`errors.go:178-183`; `auth/component.go:53-54`; `settings.go:27-28`).
  - Chưa có: If-None-Match→304 (OpenAPI có khai), Deprecation/Sunset, `Accept: text/csv`, `fields`/`expand`.
  - Boolean không có tiền tố `is_`/`has_`: `confirmed`, `cancellable`, `valid`.
  - Route ngoài spec: `GET /auth/sso/{id}/logout`, `/me/notification-preferences`, `/email-templates*`, `DELETE /scim/v2/Users/{id}`.
- **AUTH-12**: email cảnh báo thiết bị lạ gửi bằng goroutine ngay trong tx, nên vẫn gửi khi tx rollback (`login.go:140-166`).
- **AUTH-15**: `features.api_tokens=false` chỉ chặn endpoint `/me`; token đã có vẫn xác thực được. Hạn 90/365 ngày hardcode.
- **IAM-11**: thiếu danh sách token không dùng quá N ngày.
- **NTF-02**: không gửi thông báo bảo mật khi đổi mật khẩu, đổi MFA, tạo token.
- **CSV-01**: file xoá sau khoảng 48 giờ thay vì 24 giờ (`dataio.go:533-547`).
- **SSO-09**: `sso.rp_logout` mặc định false (spec: true) và chặn luôn back-channel logout (`sso/config.go:38`).
- **SSO-10**: vô hiệu qua SCIM không gỡ binding và thành viên nhóm.
- **SSO-02**: không hỗ trợ `private_key_jwt`.
- **OPS-02**: `user_id` không được log (AccessLog chạy trước auth; CXM runtime).
- **OPS-04**: dừng êm không chờ job đang chạy xong.
- **OPS-06**: thiếu lệnh CLI `rotate-keys`.
- **AUD-04**: dùng denylist thay vì allowlist.
- **10.2**: không có thư mục `internal/`, nên mọi package Go đều thành API công khai.
- **9.4**: thiếu cảnh báo chứng chỉ TLS sắp hết hạn.
- **7.2**: thiếu bảng `audit_outbox`, `uploads`. Một số bảng đổi tên: `outbox_events`, `imports`/`exports`, `system_settings`. Spec nói cấu trúc bảng không phải API công khai, nên mức nhẹ.
- **Spec tự mâu thuẫn, cần chủ dự án quyết**:
  - DELETE /groups (1921) với quy tắc "không DELETE đối tượng có lịch sử" (1293).
  - `invalid_token`/`weak_password` là mã trường (1624) hay mã cấp trên (1700).
  - Email trong UserRef của danh bạ (PRIV-05).

---

## (c) Bảng chi tiết từng mã tính năng (mục 3)

Đường dẫn Go tính từ `go/core/` trừ khi ghi khác.

| Mã | KL | Bằng chứng | Ghi chú |
|---|---|---|---|
| AUTH-01 | Đ | auth/login.go:63-120 | Lỗi chung `invalid_credentials` |
| AUTH-02 | MP | auth/totp.go:12-38; mfa.go:120-180; component.go:56-61 | RFC 6238, chặn dùng lại, 10 mã khôi phục, mã hoá bằng `WEBKIT_KEYS_TOTP` đều đúng. Khoá yaml `policies.mfa_required` không có tác dụng |
| AUTH-03 | MP | auth/password.go:17-19,71-104; bloom.go:63-72 | Argon2id 19 MiB / t2 / p1 đúng. Bloom chỉ 206 mục. Policy trên trang Hệ thống không có tác dụng |
| AUTH-04 | Đ | auth/throttle.go:11-80; login.go:65-91; session.go:209-219 | Bộ đếm trong Postgres |
| AUTH-05 | Đ | login.go:82-96; password.go:61 | Tính Argon2 trên hash giả |
| AUTH-06 | MP | auth/middleware.go:160,204-210; session.go:135-193 | Cookie và thời hạn đúng. Khoá `policies.session_*` bị bỏ qua (code đọc `sessions.*`) |
| AUTH-07 | Đ | session.go:22; login.go:313-320; me.go:193-201 | 15 phút, 5 lần/15 phút |
| AUTH-08 | MP | auth/middleware.go:95-117,161-178 | Bước đăng nhập được miễn CSRF |
| AUTH-09 | Đ | login.go:476-547 | |
| AUTH-10 | Đ | login.go:432-435 | 72 giờ |
| AUTH-11 | Đ | login.go:442-458; iam/users.go:1100-1147 | |
| AUTH-12 | Đ | login.go:140-166 | Gửi cả khi tx rollback (NÊN sửa) |
| AUTH-13 | Đ | iam/users.go:786,982; rbac/handlers.go:957-960 | Đổi vai trò quản trị gián tiếp qua nhóm: CXM |
| AUTH-14 | Đ | cmd/server/main.go:275-330 | create-admin, reset-mfa, có audit. Phần "chỉ chạy được từ trong cluster": CXM |
| AUTH-15 | MP | auth/tokens.go; middleware.go:143-146; rbac/service.go:382-397 | Hạn hardcode; cờ tắt không chặn token cũ |
| AUTH-16 | Đ | 00200_auth.sql:123-132 | identities(issuer, subject) |
| AUTH-17 | Đ | mfa.go:236,273; component.go:76 | UI passkey đang được B5 sửa. Bắt buộc passkey cho super admin: CXM |
| IAM-01 | Đ | Không có DELETE trên users | |
| IAM-02 | Đ | iam/component.go:198-203; users.go:295-320 | |
| IAM-03 | Đ | users.go:745-790,918-1010 | |
| IAM-04 | Đ | users.go:947-975 | |
| IAM-05 | Đ | me.go:200; login.go:628 | |
| IAM-06 | Đ | rbac/service.go:744-918 | |
| IAM-07 | Đ | groups.go:41,500-531 | |
| IAM-08 | MP | service_accounts.go:32-181,573-580 | Lọc trong Go, không trong SQL |
| IAM-09 | Đ | iam/service.go:207-246 | |
| IAM-10 | Đ | users.go:61-104 | |
| IAM-11 | MP | iam/service.go:280-372 | Thiếu danh sách token không dùng. Khoá yaml bị setting đè |
| RBAC-01 | Đ | rbac/service.go:422-480 | |
| RBAC-02 | MP | rbac/service.go:235-243 | `audit:export` không được kiểm |
| RBAC-03 | **S** | audit/audit.go:579-584 | Auditor thiếu `audit:read` |
| Ma trận vai trò | **S** | như trên | |
| RBAC-04 | Đ | rbac/handlers.go:293,376,909 | |
| RBAC-05 | Đ | rbac/service.go:432-467 | `expires_at` lọc trong SQL |
| RBAC-06 | MP | Không có `hidden_count` | |
| RBAC-07 | MP | go/webkit/router.go:47-53; api/spectral/checkOperationRules.js:136-141 | Khởi động bị từ chối khi thiếu khai báo. Có lựa chọn thứ ba `Authenticated()` (65 op). Không đối chiếu route với OpenAPI |
| RBAC-08 | Đ | rbac/service.go:865 | |
| AUD-01 | Đ | audit.go:269-410 | |
| AUD-02 | MP | login.go:86-91 | Không audit thất bại và bị từ chối |
| AUD-03 | MP | audit.go:54-61 | UA, scope_ref, batch_id rỗng |
| AUD-04 | MP | audit.go:91-115 | Dùng denylist |
| AUD-05 | **S** | 00400_audit.sql; audit.go:500-560 | Không có grant và role; partition hỏng |
| AUD-06 | MP | audit/http.go:121-149 | 92 ngày đúng. Lọc theo phạm vi không hoạt động |
| AUD-07 | MP | audit.go:362-497,262-267 | Có chuỗi hash. Khoá HMAC hằng. Không có object lock |
| NTF-01 | Đ | notify.go:327-352 | |
| NTF-02 | MP | notify.go:105-107,482-486 | |
| NTF-03 | MP | notify.go:221,450,536 | Cờ inbox không có tác dụng |
| NTF-04 | Đ | notify.go:363-445 | |
| JOB-01..04 | Đ | jobs/jobs.go:80-266,354-372,673; platform/longop | |
| CSV-01 | MP | dataio.go:27-29,282 | Cờ không có tác dụng; giữ file 48 giờ. Wizard UI đang được B5 sửa |
| CSV-02 | MP | dataio.go:474-522 | Dùng `audit:read` thay vì `audit:export` |
| CSV-03 | Đ | dataio/csvsafe.go:5-50 | |
| CSV-04 | **S** | dataio.go:315,337-347 | batch_id luôn NULL |
| SRCH-01 | Đ | search.go:160-260 | |
| SRCH-02 | MP | search.go:316 | Cờ không có tác dụng |
| SRCH-03 | Đ | 00001_init.sql:4 | |
| SET-01 | Đ | web/.../PersonalSettingsPage.tsx:757-807 | |
| SET-02 | MP | settings.go:200-305 | Policy và session trên trang không có tác dụng |
| SET-03 | **S** | settings.go:96-150 | |
| PLT-01 | MP | platform/middleware/middleware.go:403-418 | Không kiểm schema theo OpenAPI |
| PLT-02 | Đ (thư viện) | platform/pagination | Lõi không dùng, xem phần API |
| PLT-03 | Đ | platform/errors | |
| PLT-04 | Đ (thư viện) | platform/etag | Lõi dùng mã sai và bỏ sót If-Match |
| PLT-05 | Đ | idempotency.go | |
| PLT-06 | MP | main.go:195 | Chỉ gắn rule API thường |
| PLT-07 | MP | ci.yml:60-90 | Không có codegen |
| OPS-01 | MP | main.go:208-210 | Lộ qua ingress |
| OPS-02 | MP | middleware.go:141-170 | |
| OPS-03 | MP | job-migrate.yaml; config.go:253 | `on_start` mặc định true (Helm đặt false) |
| OPS-04 | MP | webkit/app.go:155-184 | |
| OPS-05 | Đ | middleware.go:437-450 | |
| OPS-06 | MP | platform/keys | |
| OPS-07 | T | — | |
| OPS-08 / SLO | T | prometheusrule.yaml | |
| OPS-09 | T | — | |
| OPS-10 | Đ | system/system.go:152-220 | |
| SSO-01..08 | Đ | sso/sso.go; sso/oidc.go; sso/admin.go | Không hỗ trợ private_key_jwt |
| SSO-09 | MP | sso/config.go:38 | Mặc định false |
| SSO-10 | MP | sso/scim.go:270-280 | |
| SSO-11 | **S** | sso.go:388; login.go:96 | |
| SSO-12 | Đ | — | |
| PRIV-01 | MP | privacy.go:309 | Khoá yaml không có tác dụng |
| PRIV-02, PRIV-03 | Đ | 00200_auth.sql; privacy.go:319 | |
| PRIV-04 | MP | privacy.go:117-200 | Chạy bằng pool app |
| PRIV-05 | MP | iam/users.go:61-104 | |
| PRIV-06 | MP | main.go:331 | So `"prod"` |
| UI-01 | MP | webkit-app/src/shell/AppShell.tsx | Breadcrumb đang được B5 sửa |
| UI-02 | MP | createApp.tsx:179-388 | Thiếu trang kích hoạt lại; trang lỗi chưa gắn |
| UI-03 | MP | webkit-ui/src/templates/PageTemplates.tsx | Wizard đang được B5 sửa |
| UI-04 | Đ | DataStates.tsx | |
| UI-05 | MP | styles/tokens.css; ThemeContext.tsx | |
| UI-06 | MP | DataTable.tsx | Có phần sai: bulk chỉ xử lý dòng đầu |
| UI-07 | MP | Form.tsx; client.ts:140-155 | 412 đang được B5 sửa |
| UI-08 | MP | client.ts:251-293; createApp.tsx:433-481 | 401 và 403-reauth đúng. Ô OTP đang được B5 sửa |
| UI-09 | MP | i18n/index.ts | Còn chuỗi cứng |
| UI-10 | MP | AppShell.tsx:139-160 | Không bẫy focus; không có axe |

### Mục 4 và mục 6: kết luận từng dòng

**4.1 Hợp đồng module backend**

| Hạng mục | KL | Bằng chứng / ghi chú |
|---|---|---|
| Module interface | Đ | `go/module/module.go:11-22` |
| Deps | Đ | `deps.go:35-46`, có thêm `Tx`, `Settings`, `Clock` |
| Extensions | Đ | `ext.go:11-19` |
| Route thiếu quyền thì từ chối khởi động | Đ | `go/webkit/router.go:47-53` |
| Trùng tên thì từ chối khởi động | Đ | `build.go:55-118`: quyền, job, subscription, audit action, setting, route |
| Schema riêng | MP | `migrations/up.go`: không chặn đụng schema khác |
| Không import chéo | MP | Không có lint phía Go. `examples/inventory` chỉ import `go/module` và `go/platform` (test có import `go/core/audit`) |
| Audit.InTx | MP | Inventory dùng đúng (`handlers.go:79`). Lõi bỏ sót các trường hợp thất bại và bị từ chối |
| Hằng vai trò | S | `RoleAdmin` không có trong spec |

**4.2 Hợp đồng module frontend:** 5 Đ / 3 MP / 0 T / 1 S, chi tiết ở B.1 #20.

**Mục 6, SEC-01..30**

| Mức | Mã |
|---|---|
| Đ | 03, 08, 10, 12, 15, 16, 22, 23, 25 |
| MP | 02, 04, 05, 09, 11, 13, 19, 20, 21, 24, 26 |
| T | 17, 27, 29, 30 |
| S | 06, 14, 18 |
| CXM (hạ tầng) | 01, 07, 28 |

Bằng chứng nổi bật cho phần Đạt:
- Header chuẩn: `middleware.go:192-213`.
- Không CORS: `middleware.go:220`.
- Kiểm URL: `httpx.go:142`.
- Giới hạn JSON: `httpx.go:20-21,98`.
- Trusted proxies: `config.go`.
- Helm securityContext: `values.yaml:24-35`.
- Image distroless nonroot: `deploy/Dockerfile:33-42`.
- NetworkPolicy default deny kèm egress list: `networkpolicy.yaml`.
- CI có gitleaks, govulncheck, gosec, osv, trivy, SBOM, cosign, go-licenses: `ci.yml:176-290`.

**Mục 7, 8, 9, 10**

| Mục | Hạng mục |
|---|---|
| 7. Đạt | schema, tên bảng, UUIDv7, timestamptz, cột version |
| 7. Một phần | 7.2 bảng lõi; Job migrate (có `WEBKIT_DB_MIGRATE_URL` nhưng không tách quyền); 7.4 retention |
| 7. Thiếu | CronJob partition |
| 7. Sai | Tên file migration lõi |
| 8. Đạt | Thứ tự nạp và validate kèm số dòng (`config.go:300+`); danh sách env bí mật |
| 8. Một phần | Từ chối bí mật trong yaml (lọt `hmac_key`) |
| 8. Sai | Khoá 8.1 không có tác dụng (B.1 #3) |
| 9. Đạt | Vitest; ngân sách bundle 200 KB (`ci.yml:145`); quét bảo mật; Helm (2 replica, PDB, probe, NetworkPolicy) |
| 9. Một phần | Schemathesis; các bước CI; metric; cảnh báo |
| 9. Thiếu | testkit; test quyền; e2e/axe/Storybook; backup |
| 10. Đạt | Cùng số phiên bản 1.0.0 cho npm và Helm |
| 10. Một phần | `internal/` |
| 10. Thiếu | changesets; examples/hello; cơ chế deprecation; ma trận tương thích |

**Mục 11, checklist 26 dòng**

| Mức | Dòng |
|---|---|
| Đ | schema/i18n trùng tên; không ghi mã màu trực tiếp + PROD; super admin tạo bằng CLI; thông báo dữ liệu cá nhân (tính năng có) |
| S | create-webkit-app; version + If-Match; tài khoản khẩn cấp có cảnh báo |
| T | dashboard/cảnh báo/backup; pentest/DAST |
| CXM | hồ sơ cấp độ |
| MP | 16 dòng còn lại |

---

## (d) Chênh lệch route: spec, code, OpenAPI

- Số lượng: spec 134 cặp method+path; code 152 route (`go/core/*` và `cmd/server/main.go`); `api/core.openapi.yaml` 156 operation.
- Spectral: 0 lỗi, nhưng nhờ các lối thoát `x-no-if-match` (30 chỗ), `x-no-location` (4), `x-singleton` (21) và `x-root-path`.
- Cả 17 luật wk-* của 10.2 đều có (`api/.spectral.yaml`, `api/spectral/*.js`).

| Loại chênh lệch | Chi tiết |
|---|---|
| Có trong spec, thiếu trong code | Không có. Lịch sử `/{resource}/{id}/history` có cho users, groups, roles, service-accounts (`audit.go:676-679`) |
| Có trong code và OpenAPI, không có trong spec 8.x | `GET /auth/sso/{provider_id}/logout` (`sso.go:94`, trái dòng 1660 "không có /logout"); `GET, PATCH /me/notification-preferences` (`notify.go:546-547`); `GET /email-templates`, `PUT /email-templates/{code}/{locale}` (`notify.go:548-549`, tham số path không có hậu tố `_code`); `DELETE /scim/v2/Users/{id}` (`scim.go:39`) |
| Code và OpenAPI | Không route nào thiếu ở bên kia. Lệch hành vi: (1) Location khai trong OpenAPI nhưng code không gửi: /auth/sessions, /auth/password-resets, /auth/invitation-acceptances, /users:batchInvite; (2) 304 khai cho GET users/groups/roles/SA theo id nhưng code không làm; (3) 412/428 khai cho các custom method và DELETE ở B.1 #5 nhưng code không kiểm |
| Lệch quyền | GET /users/{id}: spec "user:manage hoặc chính mình", OpenAPI chỉ user:manage, code Authenticated kiểm trong handler. GET /groups/{id}/members: spec group:manage hoặc member:manage theo phạm vi, OpenAPI group:manage, code Authenticated. GET /role-bindings: spec member:manage hoặc của mình, OpenAPI member:manage, code Authenticated. `:verifyMfa/:enrollMfa/:confirmMfa/:confirmLink/:webauthnChallenge`: spec là phiên chờ, OpenAPI `authenticated`, code Public kiểm phiên chờ trong handler. `/scim/v2/*` không có x-permission (được miễn) |
| Tài liệu | `/api/docs` chỉ là trang stub dẫn tới `core.openapi.yaml` (`system.go:279-293`), không gộp spec của module (trái dòng 2229) |

### Mã lỗi (catalog 6.2, dòng 1527-1626)

| Loại | Mã |
|---|---|
| Có trong spec, không bao giờ được phát | `method_not_allowed` (không gắn handler); `not_allowed_parent` (mã trường, lõi không có cây nên chấp nhận được) |
| Phát trong code, không có trong spec | `precondition_failed`, `precondition_required` (vi phạm); `invalid_token`, `weak_password`, `breached_password` ở cấp trên với 422 (spec mơ hồ); mã trường `not_found` (`examples/inventory/store.go:123`, đúng ra là `not_found_reference`) |
| Nguy cơ | `apierr.New` với mã chưa đăng ký trả 500. `errInvalidToken` được tạo lúc nạp package (`auth/login.go:492`), hiện không dùng |

---

## Phụ lục: những gì chưa xác minh

- Danh sách route lúc chạy (`server routes`) chưa chạy để tránh migrate trên DB dùng chung. Danh sách route ở (d) lấy tĩnh.
- Hành vi runtime của 404/405 từ chi, Idempotency với upload lớn hơn 1 MB, và việc log `user_id`.
- SEC-01, SEC-07, SEC-28 và các mục hạ tầng (mã hoá volume, NTP, Pod Security Standards ở namespace).
- Các mục UI B5 đang sửa: OTP, passkey, wizard CSV, 412, breadcrumb.
- Kết quả nâng Go và dependency của B6.
