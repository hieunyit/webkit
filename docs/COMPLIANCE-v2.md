# Báo cáo tuân thủ thiết kế webkit 1.0 — lần 2 (C2)

- Ngày kiểm: 2026-12-11, sau đợt D1–D5 và E1 (module Go `github.com/hieunyit/webkit`, npm `@hieunyit/webkit-*`). Bản lần 1 lưu ở `docs/COMPLIANCE-v1.md`.
- Kiểm toán **chỉ đọc**. Kết luận dựa trên code thật (grep, đọc file), kèm các lần chạy kiểm chứng sau:
  - `go run ./cmd/server routes` trong `golang:1.26` trên DB riêng `webkit_c2`: 157 route (152 lõi + 5 inventory). DB đã xoá sau khi chạy.
  - Đối chiếu route/quyền giữa code, `api/core.openapi.yaml` và spec 8.x bằng script.
  - `helm template` (alpine/helm 3.16.2) cho PrometheusRule.
  - Một subagent Explore quét `web/`. Mọi thay đổi trạng thái của mục PHẢI đều đã được tự kiểm lại bằng file:dòng.
- `docs/internal/progress/*.md` chỉ dùng để định hướng, không dùng làm bằng chứng.
- Ký hiệu: **Đ** = Đạt, **MP** = Một phần, **T** = Thiếu, **S** = Sai, **CXM** = chưa xác minh. Trọng số: Đ = 1, MP = 0,5.
- **Về danh sách 333 mục:**
  - v1 chỉ liệt kê từng mã cho mục 3, 4.1, SEC và một phần mục 7–11.
  - Với mục 2 (21), 4.2 (9), 5 (33), tab API (69) và checklist (26), v2 **tái dựng** danh sách sao cho số Đ/MP/T/S của v1 khớp đúng với bảng tóm tắt v1. Trạng thái v1 của từng dòng tái dựng là suy ra từ B.1/B.2/(d) của v1, đánh dấu "(td)".
  - Bảng chi tiết mục 3 của v1 cộng ra 54 Đ / 44 MP, trong khi tóm tắt v1 ghi 53/45. v2 dùng tóm tắt (lệch 1 mục, < 0,2 điểm %).

---

## (a) Bảng điểm

| Mục spec | Số mục | v1 Đ/MP/T/S | v2 Đ/MP/T/S | Thay đổi chính |
|---|---|---|---|---|
| 2. Kiến trúc & công nghệ | 21 | 14/2/4/1 | 15/2/4/0 | create-webkit-app sinh dự án build được. sqlc, oapi-codegen, openapi-typescript, shadcn vẫn thiếu |
| 3. Tính năng (96 mã + ma trận + UI-01..10) | 107 | 53/45/3/6 | 72/34/0/1 | RBAC-03/ma trận, SET-03, CSV-04, khoá yaml, AUD-03/06 đạt. SSO-11 vẫn sai |
| 4. Hợp đồng module (4.1 + 4.2) | 18 | 10/6/0/2 | 14/4/0/0 | RoleAdmin bỏ. Quyền bắt buộc ở route/nav |
| 5. Chuẩn giao diện | 33 | 17/14/2/0 | 18/15/0/0 | Lọc/sắp xếp lên URL. Có axe + Playwright (CI không chạy) |
| 6. SEC-01..30 (27 mục chấm, 3 CXM) | 27 | 9/11/4/3 | 14/13/0/0 | CSP cho SPA, Origin bắt buộc, SMTP/DB TLS, khoá HMAC |
| 7. Dữ liệu & migration | 10 | 5/3/1/1 | 6/3/0/1 | Có CronJob partitions. Tên file migration vẫn sai |
| 8. Cấu hình | 4 | 2/1/0/1 | 2/2/0/0 | Khoá 8.1 có tác dụng (trừ `sso.rp_logout`) |
| 9. Chất lượng, CI, vận hành | 13 | 4/4/5/0 | 4/7/2/0 | Testkit web, e2e, runbook backup |
| 10. Phiên bản & quản trị | 6 | 1/1/4/0 | 1/1/4/0 | Không đổi |
| Tab Chuẩn API (td) | 69 | 31/21/10/7 | 39/22/8/0 | If-Match, mã lỗi, 404/405, 422, phân trang đã có |
| 11. Checklist (25 mục chấm + 1 CXM) | 25 | 4/16/2/3 | 8/16/0/1 | |
| **Tổng** | **333** | **150 / 124 / 35 / 24** | **193 / 119 / 18 / 3** | |
| **Tỷ lệ có trọng số** | | **63,7 %** | **75,8 %** | **+12,1 điểm** |

v2 tính như sau: (193 + 119 × 0,5) / 333 = 252,5 / 333.

---

## (b) Vi phạm còn lại

### B.1 PHẢI / KHÔNG ĐƯỢC

Sắp theo mức ảnh hưởng.

| # | Mã / spec | Vi phạm | Bằng chứng | Đề xuất |
|---|---|---|---|---|
| 1 | SSO-11, checklist "tài khoản khẩn cấp có cảnh báo" | Tài khoản khẩn cấp đăng nhập local (chế độ enforced) không có audit `sso.break_glass` và không có cảnh báo super admin. Chỉ đường SSO có audit | `go/core/auth/login.go:103-105` (chỉ chặn hoặc cho qua); `go/core/sso/sso.go:388-389` | Trong `PasswordLogin`, khi `isBreakGlass` và mode=enforced: `auditOutcome("sso.break_glass")` và `Notify` super admin |
| 2 | SEC-14, AUD-05, 7.3 | DDL vẫn chạy trong tiến trình app và hàng đợi job: `Init` gọi `EnsurePartitions` bằng pool app; job `audit.partitions`/`audit.retention` DETACH/DROP qua `MaintenanceDB` khi app có `WEBKIT_DB_MIGRATE_URL`. Helm Deployment nạp `WEBKIT_DB_MIGRATE_URL` vào pod app (optional), nên app cầm thông tin role DDL. Spec: "không chạy trong tiến trình app hay hàng đợi job" | `go/core/audit/audit.go:764-787, 857-875`; `deploy/helm/webkit/templates/deployment.yaml:80-85` | Bỏ env migrate khỏi Deployment. Bỏ hai job audit DDL. Chỉ CronJob `partitions` làm việc này (đã có: `cronjob-partitions.yaml`, `go/webkit/cli.go:146-162`) |
| 3 | API 5.1, checklist "version + If-Match" | Phần lớn thao tác đã kiểm If-Match (428/412). Còn thiếu: `POST /users/{id}:anonymize` (OpenAPI có khai If-Match/412/428 nhưng code không kiểm); `/jobs/{id}:cancel|:retry`; DELETE sso-group-mappings và identities. Có 6 bản sao `checkIfMatch` riêng, không dùng `platform/etag` | `go/core/privacy/privacy.go:605-640`; `go/core/{iam/service.go:400, rbac/pagination.go:42, dataio/http.go:65, me/me.go:101, settings/settings.go:451, notify/http.go:365}` | Gọi kiểm If-Match trong `handleAnonymizeUser`. Gộp về `platform/etag` |
| 4 | API 4, PLT-02 | Mọi danh sách đã có `page_size/page_token/next_page_token`, nhưng 18 handler nạp **toàn bộ** hàng vào bộ nhớ rồi cắt (`pagination.Slice`). Token chứa offset, không chứa khoá sắp xếp + id. Khoá ký lấy từ `WEBKIT_KEYS_CSRF`, có hằng dự phòng khi thiếu, không dùng `WEBKIT_KEYS_PAGE_TOKEN` (8.2/OPS-06). `/me/login-history` cắt cứng `LIMIT 200` trước khi phân trang | `go/platform/pagination/offset.go:27-33, 101-123`; `go/core/me/me.go:415` | Dùng `pagination.Codec` (keyset, keyring `WEBKIT_KEYS_PAGE_TOKEN`) với LIMIT trong SQL |
| 5 | RBAC-06, SEC-09, API 4.1/1458 | Không có `hidden_count` ở đâu (grep 0 kết quả ở go/api/web). Danh sách service account vẫn lọc quyền bằng vòng lặp Go | `go/core/iam/service_accounts.go:584-590` | Đưa điều kiện quyền vào SQL; trả `hidden_count` |
| 6 | API 7, PLT-06 | Chỉ gắn `RegularAPIRule`. Các rule `SearchRule`, `ImportExportRule`, `SCIMRule`, `ClientErrorsRule`, `SSOAuthRule`, `SSOBackchannelLogoutRule` có sẵn nhưng không gắn ở đâu. Không có cảnh báo đọc > 20.000 bản ghi/giờ. Backchannel không kiểm dải IP IdP | `go/webkit/serve.go:57`; `go/platform/ratelimit/ratelimit.go:281-317`; `go/core/sso/sso.go:544-560` | Gắn rule theo route (RouteOption) và thêm allowlist CIDR IdP |
| 7 | API 1.2/5.3 | 201 thiếu Location ở `POST /auth/sessions`, `/auth/invitation-acceptances`, `/auth/password-resets` (201 Session) và `users:batchInvite` | `go/core/auth/handlers.go:125,297,311`; `go/core/iam/users.go:547` | Location `/api/v1/auth/sessions/current`. Ghi ngoại lệ cho batch |
| 8 | AUD-02 | Ghi bị từ chối ở router đã audit, **nhưng ghi cả GET** (spec: đọc bị từ chối chỉ vào log/metric). Từ chối trong handler (route `Authenticated()` tự kiểm quyền) không được audit | `go/webkit/router.go:114-121` | Chỉ `RecordDenied` khi method không an toàn. Gọi `RecordDenied` ở các handler tự kiểm quyền |
| 9 | 7.3 | Tên migration lõi `202612010000_init.sql`…`00600_*.sql` không theo `YYYYMMDDHHMM_mo_ta.sql`. Không kiểm migration module chỉ đụng schema của nó | `go/migrations/core/`; `go/migrations/up.go:14-37` | Ghi ngoại lệ/ADR, hoặc đổi tên ở major |
| 10 | SEC-20 | `http.Server` chỉ đặt `ReadHeaderTimeout`, không có `ReadTimeout`/`WriteTimeout` 30 giây | `go/webkit/app.go:178` | Gán từ `cfg.HTTP` |
| 11 | §5.1, §5.6 | Ngữ cảnh (`scope`) vẫn là `useState`. Không trang nào phân trang server qua URL | `web/packages/webkit-core/src/auth/AuthContext.tsx:56`; `AdminIamPage.tsx:116-122` | Đưa `scope` và `page_token` vào `useUrlState` |
| 12 | §9.1, 9.3, 10.4 | CI không bao giờ chạy e2e/axe: CI kiểm `web/playwright.config.ts`, còn file thật nằm ở `web/e2e/`. Không có Storybook, không có testkit Go, không có bộ test quyền sinh từ x-permission. Schemathesis chỉ nạp spec. Không có `examples/hello` | `.github/workflows/ci.yml:160-172`; `ls web/e2e` | Sửa đường dẫn (`-c e2e/playwright.config.ts`). Thêm `schemathesis run` trên app thật |
| 13 | 8.1, SSO-09 | `sso.rp_logout` mặc định `false` (spec: `true`) | `go/core/sso/config.go:38` | Đổi mặc định |
| 14 | AUTH-15, 8.1 `features.api_tokens` | Cờ chỉ lưu vào `Config.APITokens`, middleware không dùng, nên token đã cấp vẫn xác thực khi cờ tắt | `go/core/auth/component.go:75`; `go/core/auth/service.go:33` | Từ chối Bearer token cá nhân khi cờ tắt |
| 15 | §5.2/UI-02, UI-08 | Chưa có trang kích hoạt lại. Trang 500/mất kết nối/phiên hết hạn không được gắn. `reportClientError` không có nơi gọi. Trang quản trị thiếu: sửa user, mở khoá, reset MFA, CRUD SSO provider, tạo token SCIM, thu hồi binding | `web/packages/webkit-app/src/pages/ErrorPages.tsx:115,153,205`; `webkit-core/src/api/client.ts:385` | Bổ sung |
| 16 | UI-03, CSV-01 | Wizard nhập CSV là khung giả: bước có chuỗi cứng tiếng Anh, không tải hay gọi API. Xuất CSV không tải file về | `web/apps/demo/src/modules/inventory/pages/ResourceList.tsx:189,222-232`; `client.ts:347-354` | Nối `/imports` và Blob download |
| 17 | §5.4 | Giờ không theo `user.timezone`: không chỗ nào truyền `timeZone` | `web/packages/webkit-ui/src/components/primitives.tsx:635-660` | Lấy từ `/me` |
| 18 | §2 (bảng công nghệ), PLT-07, API 1/10.1 | Không dùng sqlc, oapi-codegen, openapi-typescript (types viết tay), shadcn/Radix. zod không sinh từ OpenAPI. Không có ADR cho các lệch này | `go.mod`; `web/packages/webkit-core/src/api/types.ts` | ADR hoặc chuyển công cụ |
| 19 | AUD-07 | `object_lock` được chấp nhận trong config nhưng không có triển khai (chạy như hash_chain) | `go/platform/config/config.go:329`; `go/core/audit/audit.go:840` | Từ chối `object_lock` cho tới khi làm, hoặc làm |
| 20 | API 3.2/3.3/11, 4 | Thiếu: `Accept: text/csv` (`WriteSyncCSV` không có nơi gọi), `fields`/`expand` (có trong platform, lõi không dùng), Deprecation/Sunset. If-None-Match→304 chỉ có ở `/settings` | `go/core/dataio/dataio.go:477`; `go/platform/pagination/pagination.go:76-79`; `go/core/settings/settings.go:423` | Bổ sung |
| 21 | 10.3, 10.4 | Không có changesets, ma trận tương thích hay cơ chế deprecation | — | Bổ sung |
| 22 | §5.5, checklist "brand qua kiểm tương phản" | Kiểm AA chỉ chạy lúc runtime, không lúc build | `web/packages/webkit-ui/src/theme/ThemeContext.tsx:43-66` | Script build |

**Lỗi mới phát hiện (không có ở v1):**
- `deploy/helm/webkit/templates/prometheusrule.yaml:8-32`: khối luật SLO bị chèn **bên trong** `{{- with .Values.metrics.prometheusRule.labels }}` ở metadata. Mặc định labels rỗng nên khối bị bỏ qua (helm lint vẫn sạch). Khi đặt `metrics.prometheusRule.labels`, `helm template` lỗi `nil pointer evaluating ... .Values.metrics` (đã chạy thử). Các luật SLO còn bị khai trùng ở dòng 79-95.
  - Đề xuất: xoá dòng 10-31, đóng `{{- end }}` ngay sau `toYaml`.
- Helm Deployment nạp `WEBKIT_DB_MIGRATE_URL` cho pod app (xem #2).

### B.2 NÊN và lệch nhẹ

**Không đổi so với v1**
- AUTH-12: email thiết bị lạ gửi bằng goroutine trong tx (`login.go:167-169`).
- AUD-04 / SEC-11: vẫn dùng denylist.
- CSV-01: file giữ khoảng 48 giờ.
- SSO-10: vô hiệu qua SCIM không gỡ binding.
- SSO-02: không có `private_key_jwt`.
- OPS-02: AccessLog đọc actor từ ctx của chính nó, không thấy actor do auth gắn ở tầng trong (`middleware.go:168`, CXM runtime).
- OPS-03: `migrate.on_start` mặc định true.
- OPS-04: dừng êm không chờ job đang chạy.
- OPS-06: thiếu `rotate-keys`.
- PLT-01: middleware không kiểm body theo OpenAPI.
- Accept-Language cho title lỗi.

**Giao diện (web/)**
- Sidebar thu gọn, theme, mật độ và cấu hình bảng chỉ lưu `localStorage`, không theo tài khoản (SET-01, §5.6). `DataTable.tsx:76-92`.
- 429 không tự gửi lại (`retryOn429` không ai bật).
- Còn 3 mức bóng (spec: 2, `tokens.css:68-71`).
- Còn chuỗi cứng: `DataTable.tsx:171,327`, `client.ts:188-191`, `PageTemplates.tsx:223`.
- `examples/` không được lint.
- Trùng route giữa module chỉ báo lỗi lúc runtime trong `createApp`, không lúc build.
- 412 chỉ dùng ở trang Hệ thống.

**Tài liệu và đối chiếu**
- 10.2: chỉ có `go/core/auth/internal`. Các package khác đều là API công khai.
- 9.4: thiếu cảnh báo chứng chỉ TLS sắp hết hạn và cảnh báo SIEM riêng (super admin, break-glass, tắt MFA). Hiện chỉ ghi trong `docs/runbook.md:56-60`.
- Không có README gốc. Đầu mối lỗ hổng có ở `/.well-known/security.txt`.
- Lệch quyền OpenAPI ↔ code (xem phần (e)).

**Spec tự mâu thuẫn, giữ như v1**
- DELETE /groups.
- `invalid_token`/`weak_password` là mã cấp trên hay mã trường.
- Email trong UserRef.

---

## (c) Cải thiện và hồi quy

**Đã cải thiện (v1 → v2), đã tự kiểm chứng**

| Mã | v1 → v2 | Bằng chứng |
|---|---|---|
| §2 create-webkit-app / checklist 1 | S → Đ | `tools/create-webkit-app/index.mjs:94-106` sinh main.go đúng mẫu 4.1; deps `@hieunyit/webkit-*`; `test.mjs:85-113` build dự án sinh ra; `cmd/server/main.go:10-14` còn 3 dòng; `go/webkit/defaults.go:35` `MustLoadConfig` |
| RBAC-03, ma trận, RBAC-02, CSV-02, 4.1 hằng vai trò | S/MP → Đ | `go/core/rbac/service.go:231-235` coreMatrix; `go/core/audit/http.go:548` audit:export; `go/module/module.go:49-53` (không còn RoleAdmin) |
| SET-03, SET-02, AUTH-02, AUTH-06 | S/MP → Đ | `settings.go:62-85` InitialFromConfig; `:137-181` cảnh báo theo giá trị hiệu lực (gồm `inactive_lock_disabled`); `auth/service.go:173-185` đọc core.session |
| 8.1 (phần lớn), NTF-03, SRCH-02, PRIV-01 | S/MP → MP/Đ | `dataio.go:685-686`, `notify.go:547-548`, `search.go:317-318`, `privacy.go:318`, `audit.go:839-841` |
| AUTH-03 | MP → Đ | `go/core/auth/common_passwords.bloom` (3,4 MB, khoảng 1 triệu mục) |
| AUTH-08, SEC-04, API CSRF | MP → Đ | `auth/middleware.go:95-117`: Origin bắt buộc với mọi ghi không Bearer. Token phiên cho các bước sau |
| SEC-06, SEC-18 | S → Đ | `settings.go:249-253` (không còn password); `notify/notify.go:154,357`; `config.go:389-399` (verify-full, HMAC) |
| AUD-07 (khoá), SEC-06 | S → MP | `audit.go:276-299` ResolveHMACKey (không còn hằng); `config.go:666` `hmac_key` là bí mật |
| AUD-03, AUD-06, CSV-04 | MP/S → Đ | `module/deps.go:106-108` Scope/BatchID/Result; `serve.go:44` audit.Middleware (UA); `dataio.go:318,570-572` |
| AUD-02 | MP → MP (tốt hơn) | `login.go:96,220`; `router.go:114-121` |
| SEC-02, SEC-21 | MP → Đ | `serve.go:91,123-124`; `middleware.go:192-208` |
| OPS-01 | MP → Đ | `serve.go:69-83` cổng ops `:9090` |
| PRIV-06 | MP → Đ | `cli.go:117-131` |
| PRIV-04 | MP → Đ | `202612010009_db_roles.sql` role `webkit_privacy` (cột PII) |
| SEC-14, AUD-05 | S → MP | `202612010009_db_roles.sql` (REVOKE UPDATE/DELETE/TRUNCATE audit); CronJob partitions; còn #2 |
| 7 CronJob partitions | T → Đ | `deploy/helm/webkit/templates/cronjob-partitions.yaml` |
| API If-Match / mã lỗi | S → MP / Đ | Không còn `precondition_*`; xem #3 |
| API 404/405, problem+json | S → Đ | `go/webkit/build.go:126`; `httpx.go:200-227` |
| API 422 unknown_field | S → MP | `httpx.go:101-112`. `read_only_field` hầu như không phát |
| API phân trang | S → MP | xem #4 |
| API Location | S → MP | `httpx.go:41` Created dùng ở 7 module; còn #7 |
| Spectral lối thoát | MP → Đ | `x-no-if-match`/`x-singleton`: 0 (grep). `x-no-location` còn 4 cho các 202 spec quy định |
| §4.2 quyền route/nav, eslint | S/MP → Đ | `webkit-core/src/modules/defineModule.ts:18-36`; `web/eslint.config.js:17-25,56-60` |
| §5.4 bulk "Vô hiệu hoá" | MP → Đ | `AdminIamPage.tsx:147-152` duyệt mọi dòng |
| §5.1 URL state | T → MP | `webkit-app/src/lib/urlState.ts:42-68` |
| §5.6 a11y, UI-10 | T → MP | `primitives.tsx:440-475` (bẫy focus); `web/tests/a11y.test.tsx`; `web/e2e/specs/login-and-users.spec.ts` |
| SEC-27/29/30, OPS-07/08/09 | T → MP | `docs/runbook.md`; `ci.yml:317` ZAP; `prometheusrule.yaml` burn-rate; `/.well-known/security.txt` (`serve.go:93`) |
| API dry_run | T → Đ | `rbac/handlers.go:403`; `examples/inventory/handlers.go:483-524` |

**Hồi quy: không có hồi quy code ở mục Đạt của v1.** Sau đổi tên:
- `go run ./cmd/server routes` biên dịch và chạy được.
- Không còn `github.com/fci`/`@fci/` trong code. Chỉ còn trong `.orch/tmp` là thư mục tạm.

Có 3 mục bị **hạ từ Đ → MP do v1 chấm sót**, không phải do code mới:

| Mục | Lý do |
|---|---|
| SET-01 | Theme, mật độ, sidebar, bảng lưu `localStorage`, không theo tài khoản |
| 8.2 danh sách env bí mật | `WEBKIT_KEYS_PAGE_TOKEN` khai trong config (`config.go:109`) nhưng không nơi nào dùng |
| 4.2 trùng route | Chỉ báo lỗi lúc runtime, spec yêu cầu báo lúc build |

Hai **lỗi mới do đợt D** (nằm trong mục vốn đã MP): template PrometheusRule hỏng và Helm đưa URL migrate vào pod app (xem B.1).

---

## (d) Bảng chi tiết từng mã

Đường dẫn Go tính từ `go/core/` trừ khi ghi khác.

### Mục 2 (td)
| # | Hạng mục | v1 | v2 | Bằng chứng / ghi chú |
|---|---|---|---|---|
| 1 | Không trạng thái, 2 replica | Đ | Đ | Bộ đếm auth trong Postgres (`auth/throttle.go`) |
| 2 | Một binary phục vụ API + SPA | Đ | Đ | `go/webkit/serve.go:94-96` |
| 3 | Go + chi | Đ | Đ | |
| 4 | pgx | Đ | Đ | |
| 5 | sqlc | T | T | SQL viết tay có tham số |
| 6 | goose | Đ | Đ | `go/migrations/up.go` |
| 7 | React+TS+Vite SPA | Đ | Đ | |
| 8 | Tailwind | Đ | Đ | |
| 9 | shadcn/Radix | T | T | Chỉ cva/clsx |
| 10 | TanStack Table/Query/Router | Đ | Đ | |
| 11 | RHF + zod sinh từ OpenAPI | MP | MP | zod viết tay |
| 12 | i18next vi/en | Đ | Đ | |
| 13 | OpenAPI 3.1 | Đ | Đ | `openapi: 3.1.0` |
| 14 | oapi-codegen | T | T | |
| 15 | openapi-typescript | T | T | `api/types.ts` viết tay |
| 16 | PG16 + ltree/pg_trgm | Đ | Đ | `202612010000_init.sql` |
| 17 | Job trong Postgres, không Redis | Đ | Đ | |
| 18 | SMTP qua hàng đợi | Đ | Đ | `go/webkit/defaults.go:114` queuedMailer |
| 19 | Prometheus/slog/OTel | MP | MP | user_id không vào access log (CXM) |
| 20 | Thư viện bảo mật chuẩn | Đ | Đ | |
| 21 | create-webkit-app, không chép mã khung | S | **Đ** | xem (c) |

### Mục 3
| Mã | v1 | v2 | Bằng chứng / ghi chú |
|---|---|---|---|
| AUTH-01 | Đ | Đ | `auth/login.go:63-130` |
| AUTH-02 | MP | **Đ** | mfa_required qua core.session (`auth/service.go:173-185`) |
| AUTH-03 | MP | **Đ** | bloom ~1M; `core.password_policy` có tác dụng |
| AUTH-04 | Đ | Đ | `auth/throttle.go` |
| AUTH-05 | Đ | Đ | |
| AUTH-06 | MP | **Đ** | |
| AUTH-07 | Đ | Đ | |
| AUTH-08 | MP | **Đ** | `auth/middleware.go:95-117` |
| AUTH-09..11 | Đ | Đ | |
| AUTH-12 | Đ | Đ | NÊN: goroutine trong tx (`login.go:167`) |
| AUTH-13, 14, 16, 17 | Đ | Đ | `go/webkit/cli.go:62-112` (create-admin, reset-mfa, có audit) |
| AUTH-15 | MP | MP | Cờ `api_tokens` không chặn token cũ. Hạn lấy từ `policies.*_token_max_days` (đã sửa) |
| IAM-01..07, 09, 10 | Đ | Đ | |
| IAM-08 | MP | MP | `iam/service_accounts.go:584-590` lọc trong Go |
| IAM-11 | MP | MP | Khoá yaml có tác dụng. Thiếu danh sách token không dùng |
| RBAC-01, 04, 05, 08 | Đ | Đ | |
| RBAC-02 | MP | **Đ** | audit:export được kiểm |
| RBAC-03 | S | **Đ** | `rbac/service.go:231-235` |
| Ma trận vai trò | S | **Đ** | như trên (audit:export đặt cho Auditor; cột spec mơ hồ) |
| RBAC-06 | MP | MP | Không có hidden_count |
| RBAC-07 | MP | MP | `Authenticated()` còn dùng cho khoảng 60 route. Không có kiểm tra tự động route ↔ OpenAPI |
| AUD-01 | Đ | Đ | |
| AUD-02 | MP | MP | B.1 #8 |
| AUD-03 | MP | **Đ** | `202612010004_audit.sql:10-24`; deps.go:106-108 |
| AUD-04 | MP | MP | denylist |
| AUD-05 | S | **MP** | B.1 #2 |
| AUD-06 | MP | **Đ** | Scope được ghi nên lọc theo phạm vi hoạt động |
| AUD-07 | MP | MP | Khoá đã sửa; object lock chưa có |
| NTF-01, 04 | Đ | Đ | |
| NTF-02 | MP | MP | Chưa có thông báo bảo mật khi đổi mật khẩu/MFA/token |
| NTF-03 | MP | **Đ** | `notify.go:547-548` |
| JOB-01..04 | Đ | Đ | |
| CSV-01 | MP | MP | Cờ có tác dụng. Wizard giả; giữ file ~48 giờ |
| CSV-02 | MP | **Đ** | |
| CSV-03 | Đ | Đ | |
| CSV-04 | S | **Đ** | `dataio.go:318` |
| SRCH-01, 03 | Đ | Đ | |
| SRCH-02 | MP | **Đ** | `search.go:317-318` |
| SET-01 | Đ | **MP** (v1 sót) | Chỉ thông báo lưu theo tài khoản |
| SET-02 | MP | **Đ** | |
| SET-03 | S | **Đ** | |
| PLT-01 | MP | MP | Không kiểm schema |
| PLT-02 | Đ | Đ | Thư viện tốt; lõi dùng offset (B.1 #4) |
| PLT-03, 05 | Đ | Đ | |
| PLT-04 | Đ | Đ | Lõi đã dùng mã đúng |
| PLT-06 | MP | MP | B.1 #6 |
| PLT-07 | MP | MP | Không codegen |
| OPS-01 | MP | **Đ** | Cổng ops riêng |
| OPS-02, 03, 04, 06 | MP | MP | Không đổi |
| OPS-05, 10 | Đ | Đ | |
| OPS-07 | T | **MP** | `docs/runbook.md:29-35` (pgbackrest/PITR). Không có chart |
| OPS-08 | T | **MP** | Có burn-rate, nhưng template hỏng khi đặt labels |
| OPS-09 | T | **MP** | Runbook có diễn tập |
| SSO-01..08, 12 | Đ | Đ | |
| SSO-09 | MP | MP | `sso/config.go:38` mặc định false |
| SSO-10 | MP | MP | |
| SSO-11 | S | S | B.1 #1 |
| PRIV-01 | MP | **Đ** | |
| PRIV-02, 03 | Đ | Đ | |
| PRIV-04 | MP | **Đ** | `WEBKIT_DB_PRIVACY_URL` + role |
| PRIV-05 | MP | MP | |
| PRIV-06 | MP | **Đ** | |
| UI-01 | MP | MP | Đủ thành phần thanh trên; sidebar dùng localStorage |
| UI-02 | MP | MP | Thiếu trang kích hoạt lại; trang 500/offline chưa gắn |
| UI-03 | MP | MP | Wizard giả |
| UI-04 | Đ | Đ | |
| UI-05 | MP | MP | AA chỉ runtime; 3 mức bóng |
| UI-06 | MP | MP | Bulk đã sửa; prefs localStorage; không phân trang server |
| UI-07 | MP | MP | 412 dùng 1 trang; không chặn điều hướng nội bộ |
| UI-08 | MP | MP | OTP 6 ô có; 429/offline/reportClientError chưa |
| UI-09 | MP | MP | Còn chuỗi cứng |
| UI-10 | MP | MP | Bẫy focus có; axe/e2e chưa chạy trong CI; không Storybook |

### Mục 4
| Hạng mục | v1 | v2 | Bằng chứng |
|---|---|---|---|
| 4.1 Module interface / Deps / Extensions | Đ | Đ | `go/module/*.go` |
| 4.1 Route thiếu quyền thì từ chối khởi động | Đ | Đ | `go/webkit/router.go` |
| 4.1 Trùng tên thì từ chối | Đ | Đ | `go/webkit/build.go` |
| 4.1 Schema riêng | MP | MP | `migrations/up.go` không chặn schema khác |
| 4.1 Không import chéo | MP | MP | Không lint Go |
| 4.1 Audit.InTx | MP | **Đ** | Thất bại/từ chối đã ghi (tx riêng) |
| 4.1 Hằng vai trò | S | **Đ** | `module.go:49-53` |
| 4.2 defineModule/createApp (td) | Đ | Đ | `webkit-core/src/modules/types.ts:63-73` |
| 4.2 Tải lười (td) | Đ | Đ | `createApp.tsx:401` |
| 4.2 Quyền bắt buộc ở route + nav (td) | S | **Đ** | `defineModule.ts:18-36` |
| 4.2 Ẩn nav, trang 403 (td) | Đ | Đ | `AppShell.tsx:170,199`; `createApp.tsx:128-135` |
| 4.2 Slot (td) | MP | **Đ** | Đủ 6 slot (`types.ts:4-11`) |
| 4.2 eslint boundaries (td) | MP | **Đ** | Resolver TS; chặn import tương đối |
| 4.2 Namespace i18n (td) | Đ | Đ | `i18n/index.ts:48-57` |
| 4.2 Trùng route thì build báo lỗi (td) | Đ | **MP** (v1 sót) | Chỉ báo lúc runtime (`defineModule.ts:109-117`) |
| 4.2 Lint examples/ (td) | MP | MP | `web/package.json:14` |

### Mục 5 (td)
| # | Hạng mục | v1 | v2 | Ghi chú |
|---|---|---|---|---|
| 1 | Thanh trên | Đ | Đ | `AppShell.tsx:141-369` |
| 2 | Sidebar nhớ theo user | MP | MP | localStorage (`AppShell.tsx:96,110`) |
| 3 | Banner | Đ | Đ | `AppShell.tsx:383-425` |
| 4 | Nhãn môi trường | Đ | Đ | Môi trường lạ hiện đúng tên (`primitives.tsx:283`) |
| 5 | Trạng thái trên URL | T | **MP** | Thiếu scope và trang |
| 6 | Trang xác thực | MP | MP | Thiếu kích hoạt lại |
| 7 | Cài đặt cá nhân 6 tab + inbox | Đ | Đ | `createApp.tsx:331-355` |
| 8 | 4 mục quản trị + thao tác | MP | MP | Thiếu nhiều thao tác (B.1 #15) |
| 9 | Trang lỗi | MP | MP | 500/offline/expired chưa gắn |
| 10 | Chặn tiền tố route dành riêng | Đ | Đ | `defineModule.ts:54-60` |
| 11 | ListPage | MP | MP | Xuất CSV không tải về |
| 12 | DetailPage + Lịch sử | Đ | Đ | `PageTemplates.tsx:164-230` |
| 13 | Form/412 | MP | MP | |
| 14 | Wizard | MP | MP | Khung giả |
| 15 | SettingsLayout | Đ | Đ | |
| 16 | 4 trạng thái dữ liệu | Đ | Đ | |
| 17 | Ẩn hoặc disable kèm lý do | Đ | Đ | |
| 18 | Xác nhận nêu số lượng; gõ lại tên | MP | **Đ** | `primitives.tsx:713-784`; bulk sửa |
| 19 | PROD có chữ + viền | Đ | Đ | Badge có viền; khung viền toàn màn chưa có (nhẹ) |
| 20 | Múi giờ của user | MP | MP | |
| 21 | Không spinner che trang, không alert() | Đ | Đ | |
| 22 | Link ngoài an toàn | Đ | Đ | `primitives.tsx:662-687` |
| 23 | Sao chép + mono | Đ | Đ | |
| 24 | Token màu ngữ nghĩa | Đ | Đ | |
| 25 | Kiểm AA lúc build | MP | MP | |
| 26 | Token màu tier | Đ | Đ | |
| 27 | Thang chữ/khoảng cách/bo/bóng | MP | MP | 3 mức bóng |
| 28 | Mật độ | Đ | Đ | |
| 29 | Không mã màu cứng, dark, reduced-motion, lucide | Đ | Đ | |
| 30 | Bảng | MP | MP | |
| 31 | Form | MP | MP | zod viết tay |
| 32 | Ngôn ngữ | MP | MP | |
| 33 | Trợ năng (axe trong Storybook và e2e) | T | **MP** | |

### Mục 6 — SEC
| Mã | v1 | v2 | Ghi chú |
|---|---|---|---|
| 01, 07, 28 | CXM | CXM | Hạ tầng |
| 02 | MP | **Đ** | CSP cho SPA |
| 03, 08, 10, 12, 15, 16, 22, 23, 25 | Đ | Đ | NetworkPolicy tách cổng ops |
| 04 | MP | **Đ** | |
| 05 | MP | MP | Không đổi (CXM chi tiết mật khẩu 15 ký tự khi tắt MFA) |
| 06 | S | **Đ** | |
| 09 | MP | MP | hidden_count |
| 11 | MP | MP | denylist |
| 13 | MP | MP | Không đổi |
| 14 | S | **MP** | B.1 #2 |
| 17 | T | **MP** | `runbook.md:44`. Chưa có quy trình báo mọi dự án |
| 18 | S | **Đ** | verify-full, STARTTLS |
| 19 | MP | MP | |
| 20 | MP | MP | Thiếu Read/WriteTimeout |
| 21 | MP | **Đ** | |
| 24 | MP | MP | Không đổi |
| 26 | MP | MP | |
| 27 | T | **MP** | Có luật đăng nhập thất bại; thiếu luật SIEM khác |
| 29 | T | **MP** | Có ZAP baseline; pentest là quy trình |
| 30 | T | **MP** | Có runbook và security.txt; thiếu README |

### Mục 7, 8, 9, 10
| Hạng mục | v1 | v2 | Ghi chú |
|---|---|---|---|
| 7 schema / tên bảng / UUIDv7 / timestamptz / version | Đ | Đ | |
| 7.2 bảng lõi | MP | MP | |
| 7.3 Job migrate tách role | MP | MP | Role đã tạo; pod app vẫn nhận URL migrate |
| 7.4 Giữ và xoá | MP | MP | |
| 7.3 CronJob partitions | T | **Đ** | |
| 7.3 Tên file migration | S | S | |
| 8 Thứ tự nạp + validate | Đ | Đ | `app.go:112` gọi Validate |
| 8.2 Danh sách env bí mật | Đ | **MP** (v1 sót) | PAGE_TOKEN không dùng |
| 8.2 Từ chối bí mật trong yaml | MP | **Đ** | `config.go:657-666` |
| 8.1 Khoá có tác dụng | S | **MP** | Còn `sso.rp_logout`, `features.api_tokens` |
| 9 Vitest | Đ | Đ | |
| 9.2 Ngân sách bundle | Đ | Đ | Lưu ý: kiểm inline ở CI chỉ đếm `index-*.js` (`ci.yml:145-150`) |
| 9 Quét bảo mật | Đ | Đ | |
| 9.4 Helm (2 replica, PDB, probe, NetworkPolicy) | Đ | Đ | |
| 9 Schemathesis | MP | MP | Chỉ nạp spec |
| 9.3 Các bước CI | MP | MP | e2e không chạy |
| 9.4 Metric | MP | MP | |
| 9.4 Cảnh báo | MP | MP | Template hỏng; thiếu TLS |
| 9.1 testkit | T | **MP** | Có `@hieunyit/webkit-testkit`; không có testkit Go |
| 9.1 Test quyền sinh từ x-permission | T | T | |
| 9.1 e2e/axe | T | **MP** | |
| 9.1 Storybook | T | T | |
| 9.4 Backup | T | **MP** | Có runbook, không có chart |
| 10 Cùng số phiên bản | Đ | Đ | npm 1.0.0, Chart 1.0.0 |
| 10.2 internal/ | MP | MP | |
| 10.3 changesets / deprecation / ma trận tương thích; 10.4 examples/hello | T | T | |

### Tab Chuẩn API (td, 69 mục)
| # | Hạng mục | v1 | v2 | Ghi chú |
|---|---|---|---|---|
| A01 | OpenAPI-first, code sinh từ spec | T | T | |
| A02–A04 | Thao tác chuẩn; `/api/v1` chung; path kebab, tối đa 2 cấp | Đ | Đ | |
| A05 | Tham số path `_id`/`_code` | MP | MP | `/email-templates/{code}/{locale}` |
| A06, A07 | snake_case, enum | Đ | Đ | |
| A08 | Boolean `is_`/`has_` | MP | **Đ** | Chỉ còn tham số request `dry_run`, `all`, `skip_errors` |
| A09–A11 | operationId, tên quyền/audit, GET không tác dụng phụ | Đ | Đ | |
| A12 | 201 + Location | S | **MP** | B.1 #7 |
| A13, A14 | PATCH, PUT | Đ | Đ | |
| A15 | DELETE chỉ cho đối tượng không lịch sử | MP | MP | DELETE /groups (spec mâu thuẫn) |
| A16, A17 | Không DELETE user/SA; cú pháp custom method | Đ | Đ | |
| A18 | dry_run | T | **Đ** | |
| A19 | 422 `read_only_field`/`unknown_field` | S | **MP** | |
| A20–A24 | Client bỏ qua trường lạ; SSO/SCIM ngoại lệ; định dạng dữ liệu | Đ | Đ | |
| A25 | Vắng mặt vs null | MP | MP | |
| A26 | *Ref/expand | T | T | |
| A27, A28 | readOnly; cookie | Đ | Đ | |
| A29 | CSRF + Origin | MP | **Đ** | |
| A30 | Hai cách xác thực → 400; token không gọi /auth, /me | Đ | Đ | |
| A31 | Quyền hiệu lực token; cờ tắt | MP | MP | |
| A32, A33 | Không CORS; WWW-Authenticate | Đ | Đ | `errors.go:205` |
| A34 | If-None-Match → 304 | T | **MP** | Chỉ /settings |
| A35 | Accept-Language | MP | MP | |
| A36 | Accept: text/csv | T | T | |
| A37–A40 | Request-Id, Background-Request, ETag "vN", Retry-After | Đ | Đ | |
| A41 | Header RateLimit | MP | MP | Chỉ API thường |
| A42 | Idempotent-Replayed | Đ | Đ | |
| A43 | Deprecation/Sunset + metric | T | T | |
| A44 | no-store | Đ | Đ | |
| A45 | 405 + Allow | S | **Đ** | `httpx.go:214-227` |
| A46 | Phân trang token mọi danh sách | S | **MP** | B.1 #4 |
| A47 | page_size 50/200, tự hạ | MP | **Đ** | `offset.go:80-91` |
| A48 | Token HMAC + checksum bộ lọc | MP | MP | offset, khoá CSRF |
| A49 | include_total / order_by | MP | MP | |
| A50 | fields / expand | T | T | |
| A51 | Cú pháp lọc 4.1 | MP | MP | `platform/query` ít dùng |
| A52 | Lọc quyền trong SQL | MP | MP | |
| A53 | hidden_count | T | T | |
| A54 | If-Match mọi thao tác thay đổi | S | **MP** | B.1 #3 |
| A55 | Idempotency-Key | Đ | Đ | |
| A56 | Idempotency với `/imports` > 1 MB | MP | MP | `idempotency.go:270-283` giới hạn MaxBody 1 MB (CXM runtime) |
| A57 | Thao tác dài 202 + Location | MP | MP | |
| A58 | batch tất cả hoặc không | MP | MP | |
| A59 | Mọi lỗi là problem+json | S | **Đ** | |
| A60 | Trường mở rộng | Đ | Đ | |
| A61 | Danh mục mã lỗi | S | **Đ** | Không còn `precondition_*`. `method_not_allowed` đã phát. Phần mơ hồ của spec giữ nguyên |
| A62 | Dùng mã trạng thái | MP | MP | 304 thiếu phần lớn |
| A63 | Giới hạn auth trong Postgres + API 600/phút | Đ | Đ | |
| A64 | Giới hạn search/import/export/client-errors/SCIM | MP | MP | B.1 #6 |
| A65 | Cảnh báo 20k bản ghi; dải IP IdP | T | T | |
| A66 | Phủ danh mục endpoint | MP | MP | Xem (e) |
| A67 | 17 luật Spectral, không lối thoát | MP | **Đ** | |
| A68 | oasdiff + Schemathesis + ma trận vai trò | MP | MP | |
| A69 | `/api/docs` gộp spec + middleware kiểm schema | T | T | `/api/docs` chỉ phục vụ spec lõi (`serve.go:85-91`) |

### Mục 11 — checklist
| # | Dòng | v1 | v2 |
|---|---|---|---|
| 1 | create-webkit-app | S | **Đ** |
| 2 | webkit.yaml đủ khoá; bí mật chỉ trong Secret | MP | **Đ** |
| 3 | Schema/i18n trùng tên | Đ | Đ |
| 4 | Brand + kiểm tương phản | MP | MP |
| 5 | Endpoint trong spec, Spectral, không phá vỡ | MP | MP |
| 6 | x-permission, kiểm đúng phạm vi | MP | MP |
| 7 | Quyền mới có vai trò mặc định | MP | **Đ** |
| 8 | Lọc trong SQL, chỉ đếm | MP | MP |
| 9 | Audit cùng tx, đã che | MP | MP |
| 10 | version + If-Match | S | **MP** |
| 11 | Migration chỉ mở rộng | MP | MP |
| 12 | Handler idempotent | MP | MP |
| 13 | Trang từ mẫu, 4 trạng thái, quyền | MP | MP |
| 14 | Không mã màu, PROD | Đ | Đ |
| 15 | Không thiếu khoá i18n; axe | MP | MP |
| 16 | CI đủ bước và xanh | MP | MP |
| 17 | Không còn cảnh báo cấu hình nới lỏng | MP | **Đ** |
| 18 | Dashboard/cảnh báo/backup | T | **MP** |
| 19 | Super admin bằng CLI | Đ | Đ |
| 20 | Kiểm thử SSO | MP | MP |
| 21 | Tài khoản khẩn cấp có cảnh báo | S | S |
| 22 | Super admin dùng passkey | MP | MP |
| 23 | Thông báo dữ liệu cá nhân | Đ | Đ |
| 24 | Pentest/DAST | T | **MP** |
| 25 | SEC-18..23, WAL | MP | MP |
| 26 | Hồ sơ cấp độ | CXM | CXM |

---

## (e) Route: code, spec, OpenAPI

Số liệu từ `server routes` lúc chạy:
- 157 route: 152 lõi + 5 inventory.
- OpenAPI lõi: 156 operation, gồm 4 route ngoài `/api/v1` là `/healthz`, `/readyz`, `/metrics`, `/api/docs`.
- Spec 8.x: 129 cặp method+path parse được.

| Loại | Kết quả |
|---|---|
| Code ↔ OpenAPI | Khớp 152/152; không thiếu bên nào (trừ 4 route vận hành chỉ có trong OpenAPI). `/metrics`, `/readyz` nay ở cổng ops 9090 |
| Spec có, code không | Không có. `/{resource}/{id}/history` có cho users, groups, roles, service-accounts (`audit/audit.go:880-883`) |
| Code có, spec không | `GET /auth/sso/{id}/logout` (trái 1660 "không có /logout"); `GET, PATCH /me/notification-preferences`; `GET /email-templates`, `PUT /email-templates/{code}/{locale}`. `DELETE /scim/v2/*` và `/scim/v2/Groups*` hợp lệ theo RFC 7644 (spec 2188) |
| Quyền: OpenAPI ↔ code | Code dùng `Authenticated()` và tự kiểm trong handler, trong khi OpenAPI khai quyền cụ thể. Gồm: `/service-accounts*` (OpenAPI `member:manage`, 10 op), `/role-bindings*` (4), `/audit-events*`, `/audit-actions` (`audit:read`), `GET /users/{id}` (`user:manage`), `GET /groups/{id}/members` (`group:manage`). Code để `Public` nhưng OpenAPI khai `authenticated`: `/auth/sessions/current*` (8 op, kiểm phiên chờ trong handler), `/meta`, `/privacy-notice`, `/client-errors`. `/scim/v2/*` không có x-permission (ngoại lệ giao thức). Hành vi chấp nhận được vì handler tự kiểm, nhưng ma trận quyền không đối chiếu tự động được (RBAC-07, A68) |
| Lối thoát Spectral | `x-no-if-match`: 0, `x-singleton`: 0 (v1: 30 và 21). `x-no-location`: 4 |
| Lệch hành vi | `:anonymize` khai If-Match/412/428 nhưng code không kiểm. 201 của `/auth/sessions` khai Location nhưng không gửi (B.1 #7). 304 chỉ có ở `/settings` |
| Tài liệu | `/api/docs` chỉ phục vụ spec lõi, không gộp spec module (trái 2229) |

---

## Phụ lục: chưa xác minh
- Hành vi runtime của: Idempotency với upload > 1 MB; log `user_id` trong access log; 405 kèm Allow trên mọi route (chỉ kiểm code).
- SEC-01, 07, 28 và hạ tầng: mã hoá volume, Pod Security Standards ở namespace.
- Không chạy lại toàn bộ `go test`, Playwright hay Spectral. Kết quả E1 tự khai chưa được kiểm lại, chỉ kiểm được build qua `routes`.
- Migration `202612010009_db_roles.sql` tạo role cấp cluster `webkit_app`/`webkit_privacy`. Hai role này vẫn còn trên Postgres compose sau khi xoá DB `webkit_c2`, vì role dùng chung giữa các DB.
