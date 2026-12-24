# Báo cáo tuân thủ thiết kế webkit 1.0 — lần 3 (C3)

- Ngày kiểm: 2026-12-11, sau đợt F (F1–F4) và G (G1a–G7c). Bản trước: `docs/COMPLIANCE-v1.md` (63,7 %), `docs/COMPLIANCE-v2.md` (75,8 %).
- Kiểm toán **chỉ đọc**, độc lập. `docs/internal/progress/*.md`, `SECURITY-REVIEW.md`, `PERF.md`, `CONVENTIONS.md` chỉ dùng để biết agent tuyên bố gì; mọi mục đổi điểm đã được đối chiếu lại bằng file:dòng.
- Chấm lại **đúng 333 hạng mục của v2**, cùng cấu trúc, ký hiệu và trọng số. **Đ** = Đạt (1), **MP** = Một phần (0,5), **T** = Thiếu, **S** = Sai (0). Một mục chỉ Đ khi đáp ứng đủ đặc tả; thiếu một phần nêu trong spec thì giữ MP.
- Cách đánh số: v1/v2 tái dựng một số bảng (td). Các hàng gộp (ví dụ "IAM-01..07, 09, 10") giữ nguyên gộp như v2; số mục theo bảng tóm tắt.

**Đã chạy thật (trong phiên chấm này):**

| Việc | Kết quả |
|---|---|
| `go build ./... && go vet ./... && gofmt -l .` (docker `golang:1.26`, `-buildvcs=false`) | sạch, không in gì |
| `go test ./go/testkit -run RBAC07\|XPerm` (DB `webkit_c3`) | PASS cả 2 test (x-permission khớp router, bộ kiểm phát hiện lệch) |
| `go test -p 1 -count=1 ./go/... ./examples/...` (DB `webkit_c3`, Mailpit) | 34 gói `ok` (mọi gói core, platform, migrations, testkit, webkit, examples/hello, examples/inventory); không có test fail. 2 lần có gói báo `build failed` kiểu `could not import ... (open : no such file or directory)` do lỗi môi trường biên dịch (cache dùng chung giữa các container); chạy lại riêng thì PASS |
| `go run ./cmd/server routes` (DB `webkit_c3`) | 159 route (v2: 157) |
| `helm template` mặc định và có `metrics.prometheusRule.labels` | cả hai render OK; Deployment không có `WEBKIT_DB_MIGRATE_URL`, không `envFrom`; PrometheusRule có 7 alert, không còn lỗi nil pointer của v2 |
| Spectral (`api/.spectral.yaml`, spec lõi + inventory) | 0 lỗi (`x-no-if-match`/`x-singleton`: 0, `x-no-location`: 4) |
| `cd web && npm run check:api && lint && typecheck && test && build && check:i18n && check:budget && knip` | tất cả pass; 75 test pass (14 file); bundle đầu 153,38 KB gzip (ngưỡng 170) |
| Script đối chiếu OpenAPI: op mutate có If-Match | 34 có, 21 là ngoại lệ hợp lệ (phiên, token, SCIM, `:test`) |

Chưa chạy lại: `storybook:build`, e2e Playwright, `golangci-lint`, k6 (tin báo cáo agent, ghi CXM ở phần agent-tuyên-bố). Tích hợp Go 263 pass do người dùng chạy, tôi không lặp lại.

---

## (a) Bảng điểm

### a.1 Theo nhóm

| Mục spec | Số mục | v1 Đ/MP/T/S | v2 Đ/MP/T/S | v3 Đ/MP/T/S | % v1 | % v2 | % v3 |
|---|---|---|---|---|---|---|---|
| 2. Kiến trúc & công nghệ | 21 | 14/2/4/1 | 15/2/4/0 | 17/4/0/0 | 71,4 | 76,2 | 90,5 |
| 3. Tính năng (96 mã + ma trận + UI-01..10) | 107 | 53/45/3/6 | 72/34/0/1 | 79/28/0/0 | 70,6 | 83,2 | 86,9 |
| 4. Hợp đồng module (4.1 + 4.2) | 18 | 10/6/0/2 | 14/4/0/0 | 15/3/0/0 | 72,2 | 88,9 | 91,7 |
| 5. Chuẩn giao diện | 33 | 17/14/2/0 | 18/15/0/0 | 24/9/0/0 | 72,7 | 77,3 | 86,4 |
| 6. SEC-01..30 (27 mục chấm, 3 CXM) | 27 | 9/11/4/3 | 14/13/0/0 | 17/10/0/0 | 53,7 | 75,9 | 81,5 |
| 7. Dữ liệu & migration | 10 | 5/3/1/1 | 6/3/0/1 | 8/2/0/0 | 65,0 | 75,0 | 90,0 |
| 8. Cấu hình | 4 | 2/1/0/1 | 2/2/0/0 | 3/1/0/0 | 62,5 | 75,0 | 87,5 |
| 9. Chất lượng, CI, vận hành | 13 | 4/4/5/0 | 4/7/2/0 | 4/9/0/0 | 46,2 | 57,7 | 65,4 |
| 10. Phiên bản & quản trị | 6 | 1/1/4/0 | 1/1/4/0 | 1/2/3/0 | 25,0 | 25,0 | 33,3 |
| Tab Chuẩn API (td) | 69 | 31/21/10/7 | 39/22/8/0 | 44/20/5/0 | 60,1 | 72,5 | 78,3 |
| 11. Checklist (25 mục chấm; #26 CXM) | 25 | 4/16/2/3 | 8/16/0/1 | 12/13/0/0 | 48,0 | 64,0 | 74,0 |
| **Tổng** | **333** | **150 / 124 / 35 / 24** | **193 / 119 / 18 / 3** | **224 / 101 / 8 / 0** | **63,7** | **75,8** | **82,4** |

Phần trăm từng nhóm tính lại từ Đ/MP của từng cột (Đ + MP/2) / số mục; tổng v1/v2/v3 khớp bảng tóm tắt của các lần trước.

### a.2 Tỷ lệ có trọng số

| | Đ | MP | T | S | Tính | % |
|---|---|---|---|---|---|---|
| v1 | 150 | 124 | 35 | 24 | (150 + 124 × 0,5) / 333 = 212 / 333 | **63,7 %** |
| v2 | 193 | 119 | 18 | 3 | (193 + 119 × 0,5) / 333 = 252,5 / 333 | **75,8 %** |
| v3 | 224 | 101 | 8 | 0 | (224 + 101 × 0,5) / 333 = 274,5 / 333 | **82,4 %** |

v3 so với v2: **+6,6 điểm %** (+22 điểm); so với v1: **+18,7 điểm %**. Chuyển trạng thái: 39 mục tăng (Đ +31, MP −18, T −10, S −3; +22 điểm), 0 mục bị hạ. Chi tiết ở cột v3 từng bảng (d).

---

## (b) Vi phạm còn lại, xếp theo mức độ

### B.1 Cao (ảnh hưởng an toàn hoặc hợp đồng chính)

| # | Mã / spec | Vi phạm | Bằng chứng | Đề xuất |
|---|---|---|---|---|
| 1 | SEC-27, 9.4, OPS-08 | Không có cảnh báo SIEM/trực ca cho dùng tài khoản khẩn cấp, gán super admin, tắt MFA, đọc bất thường, chữ ký ID token sai. Sự kiện đã vào audit nhưng không có luật. Không có cảnh báo chứng chỉ TLS sắp hết hạn; không có dashboard Grafana, không có chart backup/PITR | `deploy/helm/webkit/templates/prometheusrule.yaml:15-69` (7 alert, đều về HTTP/job/outbox/đăng nhập thất bại/SLO); `ls templates` không có dashboard/cronjob backup | Thêm luật theo audit action (`sso.break_glass`, `security.bulk_read`, role binding super admin), cert-manager expiry, dashboard ConfigMap, CronJob/hướng dẫn backup |
| 2 | AUTH-15, A31, 8.1 | Cờ `features.api_tokens` chỉ chặn tạo/liệt kê; Bearer token đã cấp vẫn xác thực khi cờ tắt | `go/internal/core/auth/middleware.go:148-165` (không đọc `Cfg.APITokens`); `go/internal/core/me/me.go:651` | Từ chối Bearer cá nhân ở middleware khi cờ tắt |
| 3 | PLT-06, API 7, 2 | Các luật mới (search, import/export, client-errors, SSO authorize/callback) dùng `NewMemoryLimiter`: mỗi replica một bộ đếm, hạn mức thực tế nhân số replica, trái "không giữ trạng thái trong bộ nhớ (trừ API thường)". Cảnh báo >20.000 bản ghi/giờ đếm theo `page_size` yêu cầu, không theo số bản ghi trả về | `go/webkit/serve.go:60-71`; `go/internal/platform/ratelimit/routes.go` | Dùng `PGLimiter` (có sẵn `ratelimit.go:107`) cho các rule này; đếm theo số dòng trả về |
| 4 | SEC-11, AUD-04 | Che dữ liệu vẫn là denylist; spec: "dùng danh sách trường được phép" | `go/internal/core/audit/audit.go:86` SanitizeChanges; `go/internal/platform/log/log.go:48` | Allowlist theo action |
| 5 | Hồi quy hành vi (A66) | `GET /users/{id}` mất nhánh "hoặc chính mình" (spec dòng 1850); `GET /role-bindings` mất "hoặc binding của chính mình" (spec dòng 2000). Agent G1b/G7c ghi nhận là "hành vi đổi", OpenAPI bị sửa theo code | `go/internal/core/iam/component.go:205`; `go/internal/core/rbac/component.go:163-164` | Khôi phục nhánh tự xem (kiểm trong handler, route để `Authenticated`+kiểm) và sửa x-permission |
| 6 | 7.3 / vận hành dev (rủi ro, chưa đo) | Không còn DDL trong app; migration chỉ tạo partition tháng hiện tại + 3 tháng, phần còn lại do CronJob/CLI. Nơi không chạy CronJob (compose/dev) sẽ ghi vào partition DEFAULT; khi sau đó tạo partition cho tháng đã có dòng trong DEFAULT, Postgres từ chối `CREATE ... PARTITION OF` nếu DEFAULT đã chứa dòng thuộc khoảng đó | `go/internal/migrations/core/202612010004_audit.sql:31` (DEFAULT), `202612111100_audit_initial_partitions.sql`; `docker-compose.yml` không có job partitions | Ghi runbook dev: chạy `server partitions` theo lịch; hoặc CLI tự chuyển dòng từ DEFAULT |

### B.2 Trung bình

| # | Mã / spec | Vi phạm | Bằng chứng |
|---|---|---|---|
| 7 | AUD-02 | Ghi cả GET bị từ chối; từ chối trong handler tự kiểm quyền không audit | `go/webkit/router.go:133-138` |
| 8 | AUD-07 | `object_lock` được chấp nhận mà không có triển khai | `go/platform/config/config.go:331-332` |
| 9 | SEC-09, RBAC-06, API 4.1 | `hidden_count` chỉ có ở service account; danh sách khác (role-bindings, effective-permissions, resources) không đếm phần ngoài quyền | `go/internal/core/iam/service_accounts.go:142` |
| 10 | NTF-02, AUTH-12 | Không có thông báo bảo mật khi đổi mật khẩu/MFA/email/token; email thiết bị lạ gửi bằng goroutine trong tx | `go/internal/core/auth/login.go:183` |
| 11 | API 3.2/3.3/11 | Không có `Accept: text/csv`, `fields`/`expand` ở lõi, Deprecation/Sunset, 304 ngoài `/settings` | `dataio.go:482` (`WriteSyncCSV` không có nơi gọi); `settings.go` |
| 12 | PLT-01, PLT-07, A69, 2 | Không có middleware kiểm schema; `/api/docs` chỉ phục vụ spec lõi; Go chỉ sinh model (oapi-codegen), không sinh server; zod viết tay; shadcn chỉ một phần (Select/Checkbox native) | `go/webkit/serve.go:100-105`; `go/api/coreapi/gen.sh` |
| 13 | 9.1, 9.3 | Test quyền chưa sinh kịch bản 401/403/2xx/404; Schemathesis chỉ nạp spec; không có test đếm SQL/request (spec 9.2); `ci.yml` thiếu `typecheck`, `check:api`, `knip`, `storybook:build`, `check:budget`; e2e chỉ 1 file spec | `go/testkit/xpermission.go:41-75`; `.github/workflows/ci.yml:173-196`; `web/e2e/specs/` |
| 14 | OPS-02/03/04/06, SSO-02 | Log `user_id` chỉ khi actor ở ctx ngoài; `migrate.on_start` mặc định true; dừng êm không chờ job; chưa có `rotate-keys`; chưa có `private_key_jwt` | `middleware.go:169`; `cli.go:24-36` |
| 15 | 10.2–10.4, SEC-30 | Không có changesets, deprecation, ma trận tương thích; `internal/` chỉ ở `auth`; không có README gốc; chưa có quy trình báo mọi dự án khi lỗ hổng | `ls` gốc repo |
| 16 | CSV-01 | File nhập/xuất tồn tại ~48 giờ thay vì 24 giờ | `go/internal/core/dataio/dataio.go:35,538-548` |
| 17 | 7.2, 7.4, SEC-13/19/24/26, PRIV-05, IAM-11 | Giữ MP như v2 (không có thay đổi) | xem (d) |

### B.3 Giao diện (nhẹ)
- Theme/mật độ/sidebar/cấu hình bảng chỉ lưu `localStorage`, không theo tài khoản (SET-01, UI-01, UI-06): `webkit-ui/src/components/DataTable.tsx`, `AppShell.tsx`.
- 429 không tự chờ Retry-After (`client.ts:292`); 412 chỉ dùng ở trang Hệ thống (`AdminSystemPage.tsx:113`); không có `useBlocker`.
- Kiểm AA chỉ lúc runtime (`ThemeContext.tsx`), chưa có script build; còn 3 mức bóng (`tokens.css:69-71`).
- Admin thiếu UI thu hồi role binding (chỉ POST: `AdminRbacPage.tsx:190`); IdP SSO chỉ đọc + `:test` (cấu hình ở yaml, tác giả đã nêu).
- Trùng route module chỉ báo lúc runtime (`defineModule.ts:109-117`); `examples/` không được lint.

### B.4 Agent tuyên bố đã làm nhưng thực tế không đúng / chưa đủ

| Nguồn | Tuyên bố | Thực tế (bằng chứng) |
|---|---|---|
| G4w (`internal/progress/G4w.md`, `.orch/G_COMMON.md`) | "Gắn CI: chạy `npm run check:api` cùng lint/typecheck" | `.github/workflows/ci.yml:58-63` chỉ chạy `npm run lint` và `check:i18n`; không có `check:api`, `typecheck`, `knip`, `check:budget` |
| G2b | axe cho Storybook "gắn CI" bằng `storybook:build` + docker playwright | `ci.yml` không chứa `storybook` (grep rỗng); chỉ là lệnh trong progress |
| G2 | "CRUD ánh xạ nhóm/token SCIM, CRUD provider" | Provider chỉ xem + `:test`; không có UI thu hồi role binding (tự nêu một phần) |
| G1a/G1b/G1c, CONVENTIONS | "Mọi SQL tĩnh đi qua store" | Còn 3 câu SQL tay ngoài `dynamic.go`: `go/webkit/cli.go:78,98,102` |
| F1 | "SSO-11 đã sửa" | Code có (`login.go:122-143`) nhưng không có test nào (grep `_test.go` chỉ thấy `config_test.go`); F1 tự nhận |
| G1b / G7c | Chuyển `GET /users/{id}`, `GET /role-bindings` sang `Require` | Đúng, nhưng làm mất nhánh tự xem do spec yêu cầu (B.1 #5); không được ghi là vi phạm spec |
| G6/G6b | "Mỗi request <= 10 SQL, không N+1" | Đo tay cho login và POST /resources (`PERF.md`); không có test đếm SQL trong testkit như spec 9.2 yêu cầu |
| G4 | Sửa nhiều chỗ OpenAPI "cho khớp server" (Settings, PermissionSource, PrivacyNotice, role-binding...) | Có thể đúng, nhưng làm đổi hợp đồng so với `docs/spec.md`; tôi chỉ kiểm lại hai điểm ở B.1 #5, các điểm khác CXM |
| G5 | `golangci-lint` 0 issue | CXM: không chạy lại trong phiên này |
| F2 | "Keyset SQL thật ... khoá WEBKIT_KEYS_PAGE_TOKEN" | Đúng; lưu ý `KeyFor` vẫn có hằng dự phòng khi thiếu env ở môi trường không production (`pagination/offset.go:28-33`) |

---

## (c) Cải thiện và hồi quy

### Hồi quy (mục bị hạ điểm)
**Không có mục nào bị hạ điểm so với v2**: không có mã Đ hoặc MP của v2 giảm xuống. Các chạy lại (`build/vet/gofmt`, `routes`, `helm template`, Spectral, x-permission, web verify) không phát hiện hồi quy build/test.

Hồi quy **hành vi** (nằm trong mục vốn đã MP là A66 nên không đổi điểm; tính khắt khe thì đáng hạ nếu có mục riêng):
- `GET /users/{id}` không còn cho "chính mình" (`go/internal/core/iam/component.go:205`; spec 1850).
- `GET /role-bindings` không còn cho "binding của chính mình" (`go/internal/core/rbac/component.go:163-164`; spec 2000).
- `GET /groups/{id}/history`, `/roles/{id}/history` giờ cần `audit:read` hoặc `group:manage`/`role:manage` (đổi từ "mọi user" của v2, đúng hướng spec "quyền đọc đối tượng").

### Cải thiện v2 → v3 (đã tự kiểm chứng)

| Mã | v2 → v3 | Bằng chứng |
|---|---|---|
| §2 sqlc | T → Đ | `go/internal/core/*/sqlc.yaml`, `store/` (12 component + inventory) |
| §2 openapi-typescript | T → Đ | `web/packages/webkit-core/src/api/schema.d.ts`; `check:api` OK |
| §2 oapi-codegen, shadcn/Radix | T → MP | `go/api/coreapi/models.gen.go`; `webkit-ui/package.json:25-29` |
| SSO-11, checklist 21 | S → Đ | `go/internal/core/auth/login.go:122-143` |
| SEC-14, AUD-05, 7.3 job migrate | MP → Đ | `helm template` (Deployment không có URL migrate), `202612111100/1200`, `audit/dynamic.go:133` |
| 7.3 tên migration | S → Đ | `go/internal/migrations/core/*.sql` |
| SEC-05, SEC-20, SSO-09, SSO-10 | MP → Đ | `sso/sso.go:363,500`; `webkit/app.go:188`; `sso/config.go:40`; `sso/scim.go:268-297` |
| IAM-08, RBAC-07, checklist 6 | MP → Đ | `iam/dynamic.go:303`; test x-permission PASS; knownGaps 31 → 11 |
| API If-Match (A54, checklist 10) | MP → Đ | `privacy.go:521`, `jobs/http.go:244`, `sso/admin.go:164,213`; 0 bản sao `checkIfMatch` |
| API Location (A12), phân trang (A46, A48), lọc SQL (A52) | MP/S → Đ | `auth/handlers.go:112-114`; `pagination/keyset.go`; `iam/dynamic.go:303` |
| A01, A53, A65 | T → MP | `schema.d.ts`/`models.gen.go`; `service_accounts.go:142`; `ratelimit/routes.go` |
| 4.1 schema riêng | MP → Đ | `go/internal/migrations/guard.go` |
| 8.2 env bí mật | MP → Đ | `pagination/offset.go:28-31` |
| UI §5 #5, #6, #9, #11, #14, #20, UI-03 | MP → Đ | `urlState.ts:80,109`; `createApp.tsx:67,209,224,309`; `ImportWizard.tsx`; `AuthContext.tsx:281-291` |
| 9.1 x-permission, Storybook, 10.4 hello | T → MP | `testkit/xpermission.go`; `webkit-ui/.storybook`; `examples/hello` |
| Checklist 5 | MP → Đ | Spectral 0 lỗi; oasdiff trong CI |
| OPS-08 (PrometheusRule lỗi của v2) | vẫn MP nhưng đã sửa lỗi | `helm template` có và không labels đều OK |

Ghi chú về các sửa lỗi bảo mật của SECURITY-REVIEW (H1–H4, M1–M7) đều thấy trong code (`escalation.go`, `scim.go`, `idempotency`, `keys/seal.go`, migration `202612111200/1300`, Helm secret riêng); chúng không đổi điểm 333 mục trừ các dòng nêu ở trên.

---

## (d) Bảng chi tiết từng mã

Đường dẫn Go tính từ `go/internal/core/` trừ khi ghi khác. Cột v3 đặt cạnh v2; mục đổi điểm in đậm và có bằng chứng ở cột ghi chú (dòng bắt đầu bằng "v3:"). Mục không đổi điểm giữ ghi chú của v2 trừ khi có "v3:".

## (d) Bảng chi tiết từng mã

Đường dẫn Go tính từ `go/internal/core/` trừ khi ghi khác.

### Mục 2 (td)
| # | Hạng mục | v1 | v2 | v3 | Bằng chứng / ghi chú |
|---|---|---|---|---|---|
| 1 | Không trạng thái, 2 replica | Đ | Đ | Đ | Bộ đếm auth trong Postgres (`auth/throttle.go`) |
| 2 | Một binary phục vụ API + SPA | Đ | Đ | Đ | `go/webkit/serve.go:94-96` |
| 3 | Go + chi | Đ | Đ | Đ |  |
| 4 | pgx | Đ | Đ | Đ |  |
| 5 | sqlc | T | T | **Đ** | v3: `go/internal/core/*/sqlc.yaml` (12 component) + `examples/inventory/sqlc.yaml`; truy vấn tĩnh qua `store/`; SQL động gom ở `dynamic.go`. Còn 3 câu SQL tay ở `go/webkit/cli.go:78,98,102` (CLI) |
| 6 | goose | Đ | Đ | Đ | `go/internal/migrations/up.go` |
| 7 | React+TS+Vite SPA | Đ | Đ | Đ |  |
| 8 | Tailwind | Đ | Đ | Đ |  |
| 9 | shadcn/Radix | T | T | **MP** | v3: Radix Dialog/Tabs/Tooltip/Toast/DropdownMenu (`webkit-ui/package.json:25-29`, `components/Dialog.tsx`, `Tabs.tsx`, `Toast.tsx`, `DropdownMenu.tsx`); Select/Checkbox vẫn native; không có registry kiểu shadcn |
| 10 | TanStack Table/Query/Router | Đ | Đ | Đ |  |
| 11 | RHF + zod sinh từ OpenAPI | MP | MP | MP | zod viết tay — v3: Vẫn viết tay (`Form.tsx`, `LoginPage.tsx`); không có bước sinh zod |
| 12 | i18next vi/en | Đ | Đ | Đ |  |
| 13 | OpenAPI 3.1 | Đ | Đ | Đ | `openapi: 3.1.0` |
| 14 | oapi-codegen | T | T | **MP** | v3: `go/api/coreapi/models.gen.go` (oapi-codegen v2.9.0, `gen.sh`; CI kiểm lệch). Chỉ sinh model (Session, Meta, AuditEvent); router/handler/server interface không sinh |
| 15 | openapi-typescript | T | T | **Đ** | v3: `web/packages/webkit-core/src/api/schema.d.ts`; `npm run check:api` đã chạy: OK. Client có kiểu `api.GET/POST` (`api/typed.ts`) |
| 16 | PG16 + ltree/pg_trgm | Đ | Đ | Đ | `202612010000_init.sql` |
| 17 | Job trong Postgres, không Redis | Đ | Đ | Đ |  |
| 18 | SMTP qua hàng đợi | Đ | Đ | Đ | `go/webkit/defaults.go:114` queuedMailer |
| 19 | Prometheus/slog/OTel | MP | MP | MP | user_id không vào access log (CXM) |
| 20 | Thư viện bảo mật chuẩn | Đ | Đ | Đ |  |
| 21 | create-webkit-app, không chép mã khung | S | **Đ** | Đ | xem (c) |

### Mục 3
| Mã | v1 | v2 | v3 | Bằng chứng / ghi chú |
|---|---|---|---|---|
| AUTH-01 | Đ | Đ | Đ | `auth/login.go:63-130` |
| AUTH-02 | MP | **Đ** | Đ | mfa_required qua core.session (`auth/service.go:173-185`) |
| AUTH-03 | MP | **Đ** | Đ | bloom ~1M; `core.password_policy` có tác dụng |
| AUTH-04 | Đ | Đ | Đ | `auth/throttle.go` |
| AUTH-05 | Đ | Đ | Đ |  |
| AUTH-06 | MP | **Đ** | Đ |  |
| AUTH-07 | Đ | Đ | Đ |  |
| AUTH-08 | MP | **Đ** | Đ | `auth/middleware.go:95-117` |
| AUTH-09..11 | Đ | Đ | Đ |  |
| AUTH-12 | Đ | Đ | Đ | NÊN: goroutine trong tx (`login.go:167`) |
| AUTH-13, 14, 16, 17 | Đ | Đ | Đ | `go/webkit/cli.go:62-112` (create-admin, reset-mfa, có audit) |
| AUTH-15 | MP | MP | MP | Cờ `api_tokens` không chặn token cũ. Hạn lấy từ `policies.*_token_max_days` (đã sửa) — v3: Vẫn: `auth/middleware.go:148-165` không đọc `Cfg.APITokens`; chỉ `me/me.go:651` chặn tạo/liệt kê |
| IAM-01..07, 09, 10 | Đ | Đ | Đ |  |
| IAM-08 | MP | MP | **Đ** | v3: `iam/dynamic.go:303` lọc quyền trong SQL; `iam/service_accounts.go:138-142` `hidden_count`; `api/core.openapi.yaml:2581-2583` |
| IAM-11 | MP | MP | MP | Khoá yaml có tác dụng. Thiếu danh sách token không dùng |
| RBAC-01, 04, 05, 08 | Đ | Đ | Đ |  |
| RBAC-02 | MP | **Đ** | Đ | audit:export được kiểm |
| RBAC-03 | S | **Đ** | Đ | `rbac/service.go:231-235` |
| Ma trận vai trò | S | **Đ** | Đ | như trên (audit:export đặt cho Auditor; cột spec mơ hồ) |
| RBAC-06 | MP | MP | MP | Không có hidden_count |
| RBAC-07 | MP | MP | **Đ** | v3: Chạy: `TestRBAC07_XPermissionMatchesRouter` PASS. `testkit/xpermission_test.go:42,63-75` (hai chiều, knownGaps còn 11 mục đều "Public có chủ đích"). `routes`: 159 route = 72 Require, 51 Authenticated (tự phục vụ /me, danh mục; OpenAPI khai `authenticated`), 36 Public |
| AUD-01 | Đ | Đ | Đ |  |
| AUD-02 | MP | MP | MP | B.1 #8 — v3: Vẫn ghi cả GET bị từ chối: `webkit/router.go:133-138` không lọc method; handler tự kiểm quyền không audit |
| AUD-03 | MP | **Đ** | Đ | `202612010004_audit.sql:10-24`; deps.go:106-108 |
| AUD-04 | MP | MP | MP | denylist |
| AUD-05 | S | **MP** | **Đ** | v3: Không còn DDL trong app: `audit/dynamic.go:133-136` chỉ do `RunMaintenance`/CLI `cli.go:145-165`; migration `202612111100`, `202612111200` (REVOKE + GRANT INSERT,SELECT), `202612010009_db_roles.sql:26`. `helm template`: Deployment không có `WEBKIT_DB_MIGRATE_URL` (chỉ job-migrate, cronjob-partitions, Secret riêng `secrets.migrateSecret`) |
| AUD-06 | MP | **Đ** | Đ | Scope được ghi nên lọc theo phạm vi hoạt động |
| AUD-07 | MP | MP | MP | Khoá đã sửa; object lock chưa có — v3: Tốt hơn (HMAC epoch `202612111300`, chain head) nhưng `object_lock` vẫn được chấp nhận mà không làm gì: `config.go:331-332` |
| NTF-01, 04 | Đ | Đ | Đ |  |
| NTF-02 | MP | MP | MP | Chưa có thông báo bảo mật khi đổi mật khẩu/MFA/token — v3: Vẫn chưa gửi thông báo bảo mật khi đổi mật khẩu/MFA/token (chỉ có loại trong `notify.go:474-475`) |
| NTF-03 | MP | **Đ** | Đ | `notify.go:547-548` |
| JOB-01..04 | Đ | Đ | Đ |  |
| CSV-01 | MP | MP | MP | Cờ có tác dụng. Wizard giả; giữ file ~48 giờ — v3: Wizard/xuất đã thật; file vẫn tồn tại ~48 giờ (hết hạn 24h + purge sau 24h: `dataio.go:35,538-548`; spec: 24 giờ) |
| CSV-02 | MP | **Đ** | Đ |  |
| CSV-03 | Đ | Đ | Đ |  |
| CSV-04 | S | **Đ** | Đ | `dataio.go:318` |
| SRCH-01, 03 | Đ | Đ | Đ |  |
| SRCH-02 | MP | **Đ** | Đ | `search.go:317-318` |
| SET-01 | Đ | **MP** (v1 sót) | MP | Chỉ thông báo lưu theo tài khoản |
| SET-02 | MP | **Đ** | Đ |  |
| SET-03 | S | **Đ** | Đ |  |
| PLT-01 | MP | MP | MP | Không kiểm schema |
| PLT-02 | Đ | Đ | Đ | Thư viện tốt; lõi dùng offset (B.1 #4) — v3: Keyset thật (`pagination/keyset.go`) cho users/SA/rbac/audit/jobs/dataio/me; khoá `WEBKIT_KEYS_PAGE_TOKEN` (production bắt buộc, `config.go:394-396`); danh sách nhỏ dùng `WriteSlice` |
| PLT-03, 05 | Đ | Đ | Đ |  |
| PLT-04 | Đ | Đ | Đ | Lõi đã dùng mã đúng |
| PLT-06 | MP | MP | MP | B.1 #6 — v3: Đã gắn: `serve.go:62-71`, `ratelimit/routes.go`. Nhưng dùng chung `NewMemoryLimiter` (mỗi replica một bộ đếm) và cảnh báo 20k đếm theo `page_size` (xấp xỉ) |
| PLT-07 | MP | MP | MP | Không codegen |
| OPS-01 | MP | **Đ** | Đ | Cổng ops riêng |
| OPS-02, 03, 04, 06 | MP | MP | MP | Không đổi |
| OPS-05, 10 | Đ | Đ | Đ |  |
| OPS-07 | T | **MP** | MP | `docs/runbook.md:29-35` (pgbackrest/PITR). Không có chart |
| OPS-08 | T | **MP** | MP | Có burn-rate, nhưng template hỏng khi đặt labels |
| OPS-09 | T | **MP** | MP | Runbook có diễn tập |
| SSO-01..08, 12 | Đ | Đ | Đ |  |
| SSO-09 | MP | MP | **Đ** | v3: `sso/config.go:40` `sso.rp_logout` mặc định true |
| SSO-10 | MP | MP | **Đ** | v3: `sso/scim.go:268-297` `active=false` gỡ binding + thành viên nhóm, có audit (IAM-03) |
| SSO-11 | S | S | **Đ** | v3: `auth/login.go:122-124,129-143` audit `sso.break_glass` + mail mọi super admin. Chưa có test (grep `_test.go` không có) |
| PRIV-01 | MP | **Đ** | Đ |  |
| PRIV-02, 03 | Đ | Đ | Đ |  |
| PRIV-04 | MP | **Đ** | Đ | `WEBKIT_DB_PRIVACY_URL` + role |
| PRIV-05 | MP | MP | MP |  |
| PRIV-06 | MP | **Đ** | Đ |  |
| UI-01 | MP | MP | MP | Đủ thành phần thanh trên; sidebar dùng localStorage |
| UI-02 | MP | MP | MP | Thiếu trang kích hoạt lại; trang 500/offline chưa gắn — v3: Đã có trang kích hoạt lại, 500, offline, hết phiên (`createApp.tsx:67,209,224,309`). Còn thiếu: UI thu hồi role binding (chỉ POST, `AdminRbacPage.tsx:190`); IdP chỉ đọc + `:test` |
| UI-03 | MP | MP | **Đ** | v3: `webkit-app/src/dataio/ImportWizard.tsx` + `dataio/api.ts:51,80,104` (POST /imports, /exports, tải Blob); `ResourceList.tsx` dùng thật; có test `dataio.test.tsx` |
| UI-04 | Đ | Đ | Đ |  |
| UI-05 | MP | MP | MP | AA chỉ runtime; 3 mức bóng |
| UI-06 | MP | MP | MP | Bulk đã sửa; prefs localStorage; không phân trang server |
| UI-07 | MP | MP | MP | 412 dùng 1 trang; không chặn điều hướng nội bộ |
| UI-08 | MP | MP | MP | OTP 6 ô có; 429/offline/reportClientError chưa — v3: `reportClientError` đã gắn (`lib/clientErrors.ts:33`); 429 vẫn không tự chờ Retry-After (`client.ts:292`, `retryOn429` không ai bật) |
| UI-09 | MP | MP | MP | Còn chuỗi cứng |
| UI-10 | MP | MP | MP | Bẫy focus có; axe/e2e chưa chạy trong CI; không Storybook — v3: Có Storybook (18 file story) + axe e2e trong CI (`ci.yml:190-196`); `storybook:build`/`test:storybook-a11y` không có trong `ci.yml` |

### Mục 4
| Hạng mục | v1 | v2 | v3 | Bằng chứng |
|---|---|---|---|---|
| 4.1 Module interface / Deps / Extensions | Đ | Đ | Đ | `go/module/*.go` |
| 4.1 Route thiếu quyền thì từ chối khởi động | Đ | Đ | Đ | `go/webkit/router.go` |
| 4.1 Trùng tên thì từ chối | Đ | Đ | Đ | `go/webkit/build.go` |
| 4.1 Schema riêng | MP | MP | **Đ** | v3: `go/internal/migrations/guard.go:46-102` (regex, bắt buộc qualify schema, cấm search_path/EXTENSION); `TestPLT01_ModuleMigrationSchemaGuard` PASS |
| 4.1 Không import chéo | MP | MP | MP | Không lint Go |
| 4.1 Audit.InTx | MP | **Đ** | Đ | Thất bại/từ chối đã ghi (tx riêng) |
| 4.1 Hằng vai trò | S | **Đ** | Đ | `module.go:49-53` |
| 4.2 defineModule/createApp (td) | Đ | Đ | Đ | `webkit-core/src/modules/types.ts:63-73` |
| 4.2 Tải lười (td) | Đ | Đ | Đ | `createApp.tsx:401` |
| 4.2 Quyền bắt buộc ở route + nav (td) | S | **Đ** | Đ | `defineModule.ts:18-36` |
| 4.2 Ẩn nav, trang 403 (td) | Đ | Đ | Đ | `AppShell.tsx:170,199`; `createApp.tsx:128-135` |
| 4.2 Slot (td) | MP | **Đ** | Đ | Đủ 6 slot (`types.ts:4-11`) |
| 4.2 eslint boundaries (td) | MP | **Đ** | Đ | Resolver TS; chặn import tương đối |
| 4.2 Namespace i18n (td) | Đ | Đ | Đ | `i18n/index.ts:48-57` |
| 4.2 Trùng route thì build báo lỗi (td) | Đ | **MP** (v1 sót) | MP | Chỉ báo lúc runtime (`defineModule.ts:109-117`) |
| 4.2 Lint examples/ (td) | MP | MP | MP | `web/package.json:14` |

### Mục 5 (td)
| # | Hạng mục | v1 | v2 | v3 | Ghi chú |
|---|---|---|---|---|---|
| 1 | Thanh trên | Đ | Đ | Đ | `AppShell.tsx:141-369` |
| 2 | Sidebar nhớ theo user | MP | MP | MP | localStorage (`AppShell.tsx:96,110`) — v3: Không đổi: `AppShell.tsx` vẫn localStorage |
| 3 | Banner | Đ | Đ | Đ | `AppShell.tsx:383-425` |
| 4 | Nhãn môi trường | Đ | Đ | Đ | Môi trường lạ hiện đúng tên (`primitives.tsx:283`) |
| 5 | Trạng thái trên URL | T | **MP** | **Đ** | v3: `webkit-app/src/lib/urlState.ts:80,109` (`useUrlPagination`, `useScopeUrlSync`); gắn ở `createApp.tsx:343`; `ResourceList` dùng |
| 6 | Trang xác thực | MP | MP | **Đ** | v3: `createApp.tsx:67-68,303` route `/reactivate/$token`; `pages/auth/AuthFlowsPages.tsx:122` (backend `Reactivate_LinkPath` test G7b) |
| 7 | Cài đặt cá nhân 6 tab + inbox | Đ | Đ | Đ | `createApp.tsx:331-355` |
| 8 | 4 mục quản trị + thao tác | MP | MP | MP | Thiếu nhiều thao tác (B.1 #15) — v3: Có sửa user/khoá/mở khoá/reset MFA, ánh xạ nhóm SSO, token SCIM (`pages/admin/UserActions.tsx`, `SsoScimSections.tsx`). Thiếu thu hồi binding; IdP chỉ đọc |
| 9 | Trang lỗi | MP | MP | **Đ** | v3: `createApp.tsx:209` (500), `:224` (offline), `:309-315` (hết phiên), `lib/clientErrors.ts:33` |
| 10 | Chặn tiền tố route dành riêng | Đ | Đ | Đ | `defineModule.ts:54-60` |
| 11 | ListPage | MP | MP | **Đ** | v3: `dataio/ExportDialog.tsx`, `dataio/api.ts:80-104` tải Blob |
| 12 | DetailPage + Lịch sử | Đ | Đ | Đ | `PageTemplates.tsx:164-230` |
| 13 | Form/412 | MP | MP | MP |  |
| 14 | Wizard | MP | MP | **Đ** | v3: `dataio/ImportWizard.tsx` (tải file, ghép cột, xem trước, commit If-Match) |
| 15 | SettingsLayout | Đ | Đ | Đ |  |
| 16 | 4 trạng thái dữ liệu | Đ | Đ | Đ |  |
| 17 | Ẩn hoặc disable kèm lý do | Đ | Đ | Đ |  |
| 18 | Xác nhận nêu số lượng; gõ lại tên | MP | **Đ** | Đ | `primitives.tsx:713-784`; bulk sửa |
| 19 | PROD có chữ + viền | Đ | Đ | Đ | Badge có viền; khung viền toàn màn chưa có (nhẹ) |
| 20 | Múi giờ của user | MP | MP | **Đ** | v3: `webkit-core/src/auth/AuthContext.tsx:281-291`, `i18n/index.ts:87` (preferences.timezone > user > trình duyệt) |
| 21 | Không spinner che trang, không alert() | Đ | Đ | Đ |  |
| 22 | Link ngoài an toàn | Đ | Đ | Đ | `primitives.tsx:662-687` |
| 23 | Sao chép + mono | Đ | Đ | Đ |  |
| 24 | Token màu ngữ nghĩa | Đ | Đ | Đ |  |
| 25 | Kiểm AA lúc build | MP | MP | MP | v3: Không đổi: không có kiểm AA lúc build (grep `contrast` trong `scripts/` rỗng) |
| 26 | Token màu tier | Đ | Đ | Đ |  |
| 27 | Thang chữ/khoảng cách/bo/bóng | MP | MP | MP | 3 mức bóng — v3: Không đổi: 3 mức bóng `tokens.css:69-71` |
| 28 | Mật độ | Đ | Đ | Đ |  |
| 29 | Không mã màu cứng, dark, reduced-motion, lucide | Đ | Đ | Đ |  |
| 30 | Bảng | MP | MP | MP |  |
| 31 | Form | MP | MP | MP | zod viết tay |
| 32 | Ngôn ngữ | MP | MP | MP |  |
| 33 | Trợ năng (axe trong Storybook và e2e) | T | **MP** | MP | v3: axe e2e chạy trong CI; Storybook axe chỉ chạy tay |

### Mục 6 — SEC
| Mã | v1 | v2 | v3 | Ghi chú |
|---|---|---|---|---|
| 01, 07, 28 | CXM | CXM | CXM | Hạ tầng |
| 02 | MP | **Đ** | Đ | CSP cho SPA |
| 03, 08, 10, 12, 15, 16, 22, 23, 25 | Đ | Đ | Đ | NetworkPolicy tách cổng ops |
| 04 | MP | **Đ** | Đ |  |
| 05 | MP | MP | **Đ** | v3: SSO dùng `auth.MFARequiredFor` (`sso/sso.go:363,500`; `auth/service.go:215`); mật khẩu 15 ký tự khi không MFA `auth/password.go:66-72` |
| 06 | S | **Đ** | Đ |  |
| 09 | MP | MP | MP | hidden_count |
| 11 | MP | MP | MP | denylist — v3: Vẫn denylist: `audit.go:86` SanitizeChanges; `platform/log/log.go:48` |
| 13 | MP | MP | MP | Không đổi |
| 14 | S | **MP** | **Đ** | v3: Xem AUD-05; `deployment.yaml:80` (chỉ map key tường minh); CI `check-secrev.sh` (`ci.yml:80`) |
| 17 | T | **MP** | MP | `runbook.md:44`. Chưa có quy trình báo mọi dự án |
| 18 | S | **Đ** | Đ | verify-full, STARTTLS |
| 19 | MP | MP | MP |  |
| 20 | MP | MP | **Đ** | v3: `webkit/app.go:188` Read/Write/IdleTimeout; `config.go:196-197` 30 s |
| 21 | MP | **Đ** | Đ |  |
| 24 | MP | MP | MP | Không đổi |
| 26 | MP | MP | MP |  |
| 27 | T | **MP** | MP | Có luật đăng nhập thất bại; thiếu luật SIEM khác — v3: Có audit `sso.break_glass`, `security.bulk_read`; vẫn không có luật cảnh báo SIEM (`prometheusrule.yaml` chỉ 7 alert) |
| 29 | T | **MP** | MP | Có ZAP baseline; pentest là quy trình |
| 30 | T | **MP** | MP | Có runbook và security.txt; thiếu README |

### Mục 7, 8, 9, 10
| Hạng mục | v1 | v2 | v3 | Ghi chú |
|---|---|---|---|---|
| 7 schema / tên bảng / UUIDv7 / timestamptz / version | Đ | Đ | Đ |  |
| 7.2 bảng lõi | MP | MP | MP |  |
| 7.3 Job migrate tách role | MP | MP | **Đ** | v3: `helm template`: Deployment `WEBKIT_MIGRATE_ON_START=false`, không có URL migrate; Secret riêng `webkit-migrate-secrets` (`job-migrate.yaml:46`) |
| 7.4 Giữ và xoá | MP | MP | MP |  |
| 7.3 CronJob partitions | T | **Đ** | Đ |  |
| 7.3 Tên file migration | S | S | **Đ** | v3: `go/internal/migrations/core/202612010000_init.sql` ... `202612111450_*.sql` (YYYYMMDDHHMM) |
| 8 Thứ tự nạp + validate | Đ | Đ | Đ | `app.go:112` gọi Validate |
| 8.2 Danh sách env bí mật | Đ | **MP** (v1 sót) | **Đ** | v3: `WEBKIT_KEYS_PAGE_TOKEN` dùng ở `pagination/offset.go:28-31`, `rbac/component.go:146`, `iam/component.go:189` |
| 8.2 Từ chối bí mật trong yaml | MP | **Đ** | Đ | `config.go:657-666` |
| 8.1 Khoá có tác dụng | S | **MP** | MP | Còn `sso.rp_logout`, `features.api_tokens` — v3: Còn `features.api_tokens` không chặn Bearer (xem AUTH-15). `sso.rp_logout` đã đúng |
| 9 Vitest | Đ | Đ | Đ |  |
| 9.2 Ngân sách bundle | Đ | Đ | Đ | Lưu ý: kiểm inline ở CI chỉ đếm `index-*.js` (`ci.yml:145-150`) |
| 9 Quét bảo mật | Đ | Đ | Đ |  |
| 9.4 Helm (2 replica, PDB, probe, NetworkPolicy) | Đ | Đ | Đ |  |
| 9 Schemathesis | MP | MP | MP | Chỉ nạp spec — v3: Vẫn chỉ nạp spec (`ci.yml:173-176`), không `schemathesis run` |
| 9.3 Các bước CI | MP | MP | MP | e2e không chạy — v3: e2e đã đúng đường dẫn (`ci.yml:190-196`). `ci.yml` không có `typecheck`, `check:api`, `knip`, `check:budget`, `storybook:build` (progress G4w/G2b nói có) |
| 9.4 Metric | MP | MP | MP |  |
| 9.4 Cảnh báo | MP | MP | MP | Template hỏng; thiếu TLS — v3: Template đã sửa (`helm template` có/không labels: OK). Thiếu TLS sắp hết hạn, SIEM |
| 9.1 testkit | T | **MP** | MP | Có `@hieunyit/webkit-testkit`; không có testkit Go — v3: `go/testkit/testkit.go` (Authz giả, NewWithDB, NewUser, Env.Do) + `@hieunyit/webkit-testkit`. Thiếu fixture nhóm/quyền thật, testcontainers, test đếm SQL |
| 9.1 Test quyền sinh từ x-permission | T | T | **MP** | v3: `go/testkit/xpermission.go:41-75`: kiểm tính nhất quán route ↔ OpenAPI (tĩnh), chưa sinh kịch bản 401/403/2xx/404 |
| 9.1 e2e/axe | T | **MP** | MP |  |
| 9.1 Storybook | T | T | **MP** | v3: `web/packages/webkit-ui/.storybook`, 18 file `src/stories`; `storybook:build` không chạy trong CI |
| 9.4 Backup | T | **MP** | MP | Có runbook, không có chart |
| 10 Cùng số phiên bản | Đ | Đ | Đ | npm 1.0.0, Chart 1.0.0 |
| 10.2 internal/ | MP | MP | MP |  |
| 10.3 changesets | T | T | T |  |
| 10.3 Deprecated/Sunset + cảnh báo log | T | T | T | Không có (grep `Deprecated`, `Sunset` trong lõi) |
| 10.3 ma trận tương thích | T | T | T |  |
| 10.4 examples/hello | T | T | MP | `examples/hello/hello.go`, `hello_test.go`, `cmd/hello`; build trong `go build ./...`; không có e2e riêng trên mỗi PR |

### Tab Chuẩn API (td, 69 mục)
| # | Hạng mục | v1 | v2 | v3 | Ghi chú |
|---|---|---|---|---|---|
| A01 | OpenAPI-first, code sinh từ spec | T | T | **MP** | v3: TS: `schema.d.ts` sinh + `check:api`; Go: `models.gen.go` + CI diff. Route/handler Go không sinh từ spec |
| A02–A04 | Thao tác chuẩn; `/api/v1` chung; path kebab, tối đa 2 cấp | Đ | Đ | Đ |  |
| A05 | Tham số path `_id`/`_code` | MP | MP | MP | `/email-templates/{code}/{locale}` |
| A06, A07 | snake_case, enum | Đ | Đ | Đ |  |
| A08 | Boolean `is_`/`has_` | MP | **Đ** | Đ | Chỉ còn tham số request `dry_run`, `all`, `skip_errors` |
| A09–A11 | operationId, tên quyền/audit, GET không tác dụng phụ | Đ | Đ | Đ |  |
| A12 | 201 + Location | S | **MP** | **Đ** | v3: `auth/handlers.go:112-114` Location `/api/v1/auth/sessions/current`; `iam/users.go:385,453`. 4 ngoại lệ `x-no-location` cho 202 |
| A13, A14 | PATCH, PUT | Đ | Đ | Đ |  |
| A15 | DELETE chỉ cho đối tượng không lịch sử | MP | MP | MP | DELETE /groups (spec mâu thuẫn) |
| A16, A17 | Không DELETE user/SA; cú pháp custom method | Đ | Đ | Đ |  |
| A18 | dry_run | T | **Đ** | Đ |  |
| A19 | 422 `read_only_field`/`unknown_field` | S | **MP** | MP |  |
| A20–A24 | Client bỏ qua trường lạ; SSO/SCIM ngoại lệ; định dạng dữ liệu | Đ | Đ | Đ |  |
| A25 | Vắng mặt vs null | MP | MP | MP |  |
| A26 | *Ref/expand | T | T | T |  |
| A27, A28 | readOnly; cookie | Đ | Đ | Đ |  |
| A29 | CSRF + Origin | MP | **Đ** | Đ |  |
| A30 | Hai cách xác thực → 400; token không gọi /auth, /me | Đ | Đ | Đ |  |
| A31 | Quyền hiệu lực token; cờ tắt | MP | MP | MP | v3: Cờ `api_tokens` vẫn không chặn token đã cấp |
| A32, A33 | Không CORS; WWW-Authenticate | Đ | Đ | Đ | `errors.go:205` |
| A34 | If-None-Match → 304 | T | **MP** | MP | Chỉ /settings |
| A35 | Accept-Language | MP | MP | MP |  |
| A36 | Accept: text/csv | T | T | T |  |
| A37–A40 | Request-Id, Background-Request, ETag "vN", Retry-After | Đ | Đ | Đ |  |
| A41 | Header RateLimit | MP | MP | MP | Chỉ API thường |
| A42 | Idempotent-Replayed | Đ | Đ | Đ |  |
| A43 | Deprecation/Sunset + metric | T | T | T |  |
| A44 | no-store | Đ | Đ | Đ |  |
| A45 | 405 + Allow | S | **Đ** | Đ | `httpx.go:214-227` |
| A46 | Phân trang token mọi danh sách | S | **MP** | **Đ** | v3: Mọi danh sách có `page_size/page_token`; bảng lớn keyset (`pagination/keyset.go:94,168`); chỉ danh mục nhỏ còn cắt trong bộ nhớ (`WriteSlice`, 15 chỗ) |
| A47 | page_size 50/200, tự hạ | MP | **Đ** | Đ | `offset.go:80-91` |
| A48 | Token HMAC + checksum bộ lọc | MP | MP | **Đ** | v3: `keyset.go:60-92` HMAC + checksum bộ lọc, khoá `WEBKIT_KEYS_PAGE_TOKEN` |
| A49 | include_total / order_by | MP | MP | MP |  |
| A50 | fields / expand | T | T | T |  |
| A51 | Cú pháp lọc 4.1 | MP | MP | MP | `platform/query` ít dùng |
| A52 | Lọc quyền trong SQL | MP | MP | **Đ** | v3: `iam/dynamic.go:303`; inventory `AnyScope` + `ScopeFilter` trong SQL |
| A53 | hidden_count | T | T | **MP** | v3: Chỉ service account trả `hidden_count` (`service_accounts.go:142`); đồ thị/quan hệ khác chưa |
| A54 | If-Match mọi thao tác thay đổi | S | **MP** | **Đ** | v3: Script trên OpenAPI: 34 op mutate khai If-Match, 21 op còn lại là ngoại lệ hợp lệ (phiên, token, SCIM, `:test`); `privacy.go:521`, `jobs/http.go:244`, `sso/admin.go:164,213`; không còn bản sao `checkIfMatch` |
| A55 | Idempotency-Key | Đ | Đ | Đ |  |
| A56 | Idempotency với `/imports` > 1 MB | MP | MP | MP | `idempotency.go:270-283` giới hạn MaxBody 1 MB (CXM runtime) |
| A57 | Thao tác dài 202 + Location | MP | MP | MP |  |
| A58 | batch tất cả hoặc không | MP | MP | MP |  |
| A59 | Mọi lỗi là problem+json | S | **Đ** | Đ |  |
| A60 | Trường mở rộng | Đ | Đ | Đ |  |
| A61 | Danh mục mã lỗi | S | **Đ** | Đ | Không còn `precondition_*`. `method_not_allowed` đã phát. Phần mơ hồ của spec giữ nguyên |
| A62 | Dùng mã trạng thái | MP | MP | MP | 304 thiếu phần lớn |
| A63 | Giới hạn auth trong Postgres + API 600/phút | Đ | Đ | Đ |  |
| A64 | Giới hạn search/import/export/client-errors/SCIM | MP | MP | MP | B.1 #6 — v3: Đã gắn (xem PLT-06) nhưng bộ đếm trong bộ nhớ |
| A65 | Cảnh báo 20k bản ghi; dải IP IdP | T | T | **MP** | v3: `ratelimit/routes.go` BulkReadAlert (xấp xỉ theo page_size); `sso.go:557` allowlist CIDR theo provider |
| A66 | Phủ danh mục endpoint | MP | MP | MP | Xem (e) — v3: Hồi quy hành vi: `GET /users/{id}` mất nhánh "hoặc chính mình" (`iam/component.go:205`), `GET /role-bindings` mất "hoặc binding của chính mình" (`rbac/component.go:163-164`); trái spec 1850, 2000 |
| A67 | 17 luật Spectral, không lối thoát | MP | **Đ** | Đ |  |
| A68 | oasdiff + Schemathesis + ma trận vai trò | MP | MP | MP | v3: oasdiff có trong CI; Schemathesis chỉ nạp spec; chưa có ma trận vai trò |
| A69 | `/api/docs` gộp spec + middleware kiểm schema | T | T | T | `/api/docs` chỉ phục vụ spec lõi (`serve.go:85-91`) |

### Mục 11 — checklist
| # | Dòng | v1 | v2 | v3 | Ghi chú v3 |
|---|---|---|---|---|---|
| 1 | create-webkit-app | S | **Đ** | Đ |  |
| 2 | webkit.yaml đủ khoá; bí mật chỉ trong Secret | MP | **Đ** | Đ |  |
| 3 | Schema/i18n trùng tên | Đ | Đ | Đ |  |
| 4 | Brand + kiểm tương phản | MP | MP | MP |  |
| 5 | Endpoint trong spec, Spectral, không phá vỡ | MP | MP | **Đ** | Spectral 0 lỗi (đã chạy); route ↔ OpenAPI khớp (x-permission test); oasdiff `ci.yml:84-98` |
| 6 | x-permission, kiểm đúng phạm vi | MP | MP | **Đ** | x-permission test hai chiều (RBAC-07) |
| 7 | Quyền mới có vai trò mặc định | MP | **Đ** | Đ |  |
| 8 | Lọc trong SQL, chỉ đếm | MP | MP | MP |  |
| 9 | Audit cùng tx, đã che | MP | MP | MP |  |
| 10 | version + If-Match | S | **MP** | **Đ** | Xem A54 |
| 11 | Migration chỉ mở rộng | MP | MP | MP |  |
| 12 | Handler idempotent | MP | MP | MP |  |
| 13 | Trang từ mẫu, 4 trạng thái, quyền | MP | MP | MP |  |
| 14 | Không mã màu, PROD | Đ | Đ | Đ |  |
| 15 | Không thiếu khoá i18n; axe | MP | MP | MP |  |
| 16 | CI đủ bước và xanh | MP | MP | MP |  |
| 17 | Không còn cảnh báo cấu hình nới lỏng | MP | **Đ** | Đ |  |
| 18 | Dashboard/cảnh báo/backup | T | **MP** | MP |  |
| 19 | Super admin bằng CLI | Đ | Đ | Đ |  |
| 20 | Kiểm thử SSO | MP | MP | MP |  |
| 21 | Tài khoản khẩn cấp có cảnh báo | S | S | **Đ** | Xem SSO-11 (chưa có test) |
| 22 | Super admin dùng passkey | MP | MP | MP |  |
| 23 | Thông báo dữ liệu cá nhân | Đ | Đ | Đ |  |
| 24 | Pentest/DAST | T | **MP** | MP |  |
| 25 | SEC-18..23, WAL | MP | MP | MP |  |
| 26 | Hồ sơ cấp độ | CXM | CXM | CXM |  |

---

## (e) Route: code, spec, OpenAPI

Số liệu từ `server routes` chạy lúc chấm v3 (DB `webkit_c3`):
- 159 route (v2: 157). Ngoài ra ops port `:9090` (`/metrics`, `/readyz`).

| Loại | Kết quả |
|---|---|
| Code ↔ OpenAPI | Test `TestRBAC07_XPermissionMatchesRouter` PASS: hai chiều, quyền khớp, trừ `knownGaps` (11 route, đều Public có chủ đích: `/auth/sessions/current*` x8, `/meta`, `/privacy-notice`, `/client-errors`). v2 có 31 |
| Quyền route | 72 route `Require`, 51 `Authenticated` (đều khai `authenticated` trong OpenAPI, test khớp), 36 `Public` |
| Code có, spec không | `GET /auth/sso/{id}/logout`, `GET, PATCH /me/notification-preferences`, `GET /email-templates`, `PUT /email-templates/{code}/{locale}` (như v2) |
| Lối thoát Spectral | `x-no-if-match`: 0, `x-singleton`: 0, `x-no-location`: 4. Spectral 0 lỗi |
| Lệch spec.md do sửa OpenAPI theo server | `GET /users/{id}`, `GET /role-bindings` mất nhánh "chính mình" (xem B.1 #5) |
| Tài liệu | `/api/docs` chỉ phục vụ spec lõi (`serve.go:100-105`) |

---

## Phụ lục: chưa xác minh và ghi chú chạy
- CXM: hành vi runtime Idempotency với upload > 1 MB; SEC-01, 07, 28 và hạ tầng; `golangci-lint`, `storybook:build`, e2e Playwright, k6 (số đo `PERF.md` tin theo báo cáo).
- Lỗi `build failed` thoáng qua ở lần chạy `go test` đầu và ở một gói của lần chạy sau (`could not import ... (open : no such file or directory)`) là lỗi môi trường biên dịch, không phải lỗi mã: chạy lại riêng `go/testkit` và `go/platform/errors` đều PASS, và lần chạy toàn bộ cho 34 gói ok.
- Role cấp cluster `webkit_app`/`webkit_privacy` do migration `202612010009_db_roles.sql` tạo vẫn còn trên Postgres compose (role dùng chung giữa các DB).
