# Báo cáo tuân thủ thiết kế webkit 1.0 — lần 4 (C4)

- Ngày kiểm: 2026-12-12, trên commit `86c6ccd` (sau các đợt I, K, L, J, P1). Bản trước: `docs/COMPLIANCE-v3.md` (82,4 %), `COMPLIANCE-v2.md` (75,8 %), `COMPLIANCE-v1.md` (63,7 %).
- Kiểm toán **chỉ đọc**, độc lập. `docs/internal/progress/*.md`, `docs/internal/review-ext/*.md`, `DECISIONS.md` chỉ dùng để biết agent tuyên bố gì. Mọi mục đổi điểm đều đã đối chiếu lại bằng file:dòng hoặc tên test.
- Phương pháp **giữ nguyên v3**: cùng 333 hạng mục, cùng cách gộp hàng, cùng ký hiệu. **Đ** = ĐẠT (1), **MP** = MỘT PHẦN (0,5), **T** = CHƯA ĐẠT/thiếu, **S** = sai (0). CXM = chưa xác minh, không chấm (KHÔNG ÁP DỤNG). Một mục chỉ Đ khi đáp ứng đủ đặc tả.
- Khi `DECISIONS.md` cố ý lệch spec (SCIM không khoá tài khoản cục bộ, `object_lock` hoãn, `tamper_evidence` mặc định `none`, lô không có If-Match), mục đó **chấm theo spec**; quyết định được ghi chú bên cạnh.
- Lúc chấm có file **chưa commit** do agent khác đang làm: `README.md`, `CHANGELOG.md`, `docs/COMPATIBILITY.md`, `web/.changeset/`, sửa `web/package.json`. **Không tính** vào v4, vì chỉ chấm HEAD.

**Đã chạy thật (trong phiên này):**

| Việc | Kết quả |
|---|---|
| `go build ./... && go vet ./... && gofmt -l .` (docker `golang:1.26`) | sạch |
| `go test -p 1 -count=1 ./...` từ `go/` và `examples/` (DB `webkit_c4`) | **42 gói ok, 0 FAIL**. Gói `go/platform/batch` không có test riêng; được phủ bởi `go/internal/core/iam/users_batch_test.go` |
| Spectral (`api/.spectral.yaml`, spec lõi + inventory) | 0 lỗi. `x-no-if-match`/`x-singleton`: 0; `x-no-location`: 4 |
| `node --test api/spectral/rules.test.mjs` | 6/6 pass |
| `npm run check:api`, `lint`, `typecheck`, `vitest run`, `check:i18n`, `knip` | tất cả rc=0; **229 test pass / 27 file** (v3: 75) |
| `npm run build && check:budget` | bundle đầu **147,48 KB gzip** (ngưỡng 152; spec 200) |
| `helm template` có bật PrometheusRule, dashboard, cảnh báo cert | render OK, 10 resource; Deployment 2 replica, `WEBKIT_MIGRATE_ON_START=false`, không có `WEBKIT_DB_MIGRATE_URL`/`envFrom`; 10 alert |
| Script đối chiếu endpoint spec.md ↔ OpenAPI | mọi endpoint của spec có trong OpenAPI (4 dòng lệch là do spec gộp "GET, PATCH ..."); OpenAPI thêm 10 endpoint lô (J) |
| Script If-Match trên OpenAPI | 35 op mutate khai If-Match; 61 op không khai, gồm 8 op lô của J (xem hồi quy R1) |

Chưa chạy lại: e2e Playwright (mock và thật), `storybook:build` + axe, `golangci-lint`, k6/soak, schemathesis live. Kết quả của các bước này lấy theo báo cáo agent và đánh dấu CXM.

---

## (a) Bảng điểm

### a.1 Theo nhóm, so với v3

| Mục spec | Số mục | v3 Đ/MP/T/S | v4 Đ/MP/T/S | % v3 | % v4 | Δ |
|---|---|---|---|---|---|---|
| 2. Kiến trúc & công nghệ | 21 | 17/4/0/0 | 17/4/0/0 | 90,5 | 90,5 | 0 |
| 3. Tính năng (96 mã + ma trận + UI-01..10) | 107 | 79/28/0/0 | 89/18/0/0 | 86,9 | **91,6** | +4,7 |
| 4. Hợp đồng module | 18 | 15/3/0/0 | 15/3/0/0 | 91,7 | 91,7 | 0 |
| 5. Chuẩn giao diện | 33 | 24/9/0/0 | 27/6/0/0 | 86,4 | **90,9** | +4,5 |
| 6. SEC (27 mục chấm, 3 CXM) | 27 | 17/10/0/0 | 17/10/0/0 | 81,5 | 81,5 | 0 |
| 7. Dữ liệu & migration | 10 | 8/2/0/0 | 8/2/0/0 | 90,0 | 90,0 | 0 |
| 8. Cấu hình | 4 | 3/1/0/0 | 3/1/0/0 | 87,5 | 87,5 | 0 |
| 9. Chất lượng, CI, vận hành | 13 | 4/9/0/0 | 7/6/0/0 | 65,4 | **76,9** | +11,5 |
| 10. Phiên bản & quản trị | 6 | 1/2/3/0 | 2/1/3/0 | 33,3 | **41,7** | +8,4 |
| Tab Chuẩn API | 69 | 44/20/5/0 | 47/19/3/0 | 78,3 | **81,9** | +3,6 |
| 11. Checklist (25 mục; #26 CXM) | 25 | 12/13/0/0 | 13/12/0/0 | 74,0 | **76,0** | +2,0 |
| **Tổng** | **333** | **224/101/8/0** | **245/82/6/0** | **82,4** | **85,9** | **+3,5** |

### a.2 Tỷ lệ có trọng số

| | Đ | MP | T | S | Tính | % |
|---|---|---|---|---|---|---|
| v1 | 150 | 124 | 35 | 24 | 212 / 333 | 63,7 % |
| v2 | 193 | 119 | 18 | 3 | 252,5 / 333 | 75,8 % |
| v3 | 224 | 101 | 8 | 0 | 274,5 / 333 | 82,4 % |
| **v4** | **245** | **82** | **6** | **0** | (245 + 82 × 0,5) / 333 = **286 / 333** | **85,9 %** |

Chuyển trạng thái v3 → v4: **25 mục tăng** (MP→Đ 23; T→Đ 1 là A36; T→MP 1 là A69), **3 mục hạ**: 2 là hồi quy thật (A54, checklist #10, cùng một nguyên nhân) và 1 là hiệu chỉnh v3 chấm sót (AUD-05). Điểm ròng +11,5 → tổng 286.

---

## (b) Lỗ hổng còn lại, xếp theo tác động thực tế

Effort: **S** ≤ 1 ngày, **M** 2–5 ngày, **L** > 1 tuần.

| # | Mã | Vấn đề (bằng chứng) | Đề xuất sửa cụ thể | Effort |
|---|---|---|---|---|
| 1 | AUD-02, checklist 9 | Router chỉ audit lệnh ghi bị từ chối khi **router** từ chối (`go/webkit/router.go:272-278`, `auditDenied` :340-347). Lệnh ghi bị **handler** từ chối thì không ghi audit, mà đây lại là các lần thử leo thang: `POST /role-bindings` thiếu `member:manage` hoặc thiếu quyền của role (`go/internal/core/rbac/handlers.go:614-616, 706-710`), và 43 chỗ `Check` khác trong handler. `RecordDenied` chỉ được gọi ở router (grep) | Đưa việc ghi audit vào một chỗ chung: bọc `httpx.Fail`/`apierr.Write` để khi lỗi là `permission_denied` trên POST/PUT/PATCH/DELETE thì gọi `RecordDenied`; thêm test cho escalation qua `POST /role-bindings` | S |
| 2 | SEC-27, 9.4 cảnh báo, checklist 18 | Không có luật cảnh báo SIEM/trực ca cho dùng tài khoản khẩn cấp, gán super admin, tắt MFA, xuất dữ liệu bất thường, ID token sai chữ ký. Audit có ghi (`sso.break_glass`, `security.bulk_read`) nhưng `prometheusrule.yaml` chỉ có 10 alert HTTP/job/pool/login/SLO/cert | Thêm counter `webkit_security_events_total{action}` tăng ở các action trên, kèm PrometheusRule `for: 0m`; hoặc làm forwarder ở mục #3 và ghi luật mẫu cho SIEM | M |
| 3 | AUD-05 (hạ), 9.4 metric/cảnh báo, 8.1 | **Không có forwarder audit**. `publishRecorded` chỉ đẩy event `core.audit.recorded` vào outbox khi `audit.forward` khác rỗng (`go/internal/core/audit/audit.go:572-578`, `:799-804`), nhưng **không có consumer nào** (grep `core.audit.recorded` chỉ thấy nơi publish). Giá trị đích của `audit.forward` (Fluent Bit/OpenSearch) bị bỏ qua. Không có metric/alert "outbox audit ứ đọng"; I1 đã gỡ alert này | Viết handler outbox cho `core.audit.recorded`: đọc sự kiện cùng `audit_pii` theo quyền, rồi đẩy JSON lines ra stdout/HTTP theo `audit.forward`. Thêm gauge `webkit_audit_outbox_pending` và alert `WebkitAuditOutboxBacklog` | M |
| 4 | A54, checklist 10 (**hồi quy**) | 8 endpoint lô của đợt J (`/users:batchDisable/Enable/ResendInvitation`, `/groups/{id}/members:batchAdd/Remove`, `/role-bindings:batchDelete`, `/jobs:batchCancel/Retry`) sửa đối tượng đã có mà không cần If-Match. OpenAPI ghi rõ "không dùng If-Match" (`api/core.openapi.yaml:2012`). Spectral bỏ qua custom method ở mức collection (`api/spectral/checkOperationRules.js:227`). DECISIONS 2026-12-12 (J1) chọn cách này; spec 5.1 thì "Thay đổi đối tượng đã có PHẢI gửi If-Match" | Cho phép `items: [{id, version}]` (hoặc `if_match` theo từng id) và trả `412` theo từng id trong `errors[]`; bắt buộc ở `all_or_nothing`. Nếu giữ thiết kế hiện tại thì cần ADR và sửa spec 5.1 | M |
| 5 | PLT-06, A64 | Giới hạn tần suất cho route nhạy cảm (search, nhập/xuất, client-errors, SSO) mặc định vẫn đếm **trong bộ nhớ từng pod**. Có lựa chọn `limits.rate_limit_store=postgres` (`go/webkit/serve.go:78-83`), nhưng Helm đặt mặc định `memory` (`deploy/helm/webkit/values.yaml:262`). Cảnh báo 20.000 bản ghi vẫn đếm theo `page_size` | Đặt mặc định `postgres` trong Helm và khi `deploy_env=production`. Đếm số dòng thật trả về, ví dụ qua header nội bộ do `pagination.ServeList` đặt | S |
| 6 | AUD-04, SEC-11, checklist 9 | Che dữ liệu vẫn theo denylist. Tham số allowlist của `SanitizeChanges` (`audit.go:130`) không ai truyền (`audit.go:515` gọi không có allowlist) | Thêm `module.AuditEntry.Fields` (allowlist) hoặc đăng ký allowlist theo action trong `Permissions()`/`AuditActions()`; trường ngoài allowlist bị bỏ | M |
| 7 | RBAC-06, SEC-09, A53, checklist 8 | `hidden_count` chỉ có ở danh sách service account (`iam/service_accounts.go:138`). Role-bindings, effective-permissions, resources của inventory thì không có. I1 tự ghi "Chưa làm" | Bổ sung `hidden_count` vào `pagination.ServeList` (đếm `COUNT(*) FILTER (WHERE NOT scope_ok)`), rồi bật cho rbac và inventory | M |
| 8 | PLT-01, PLT-07, A01, A69, §2 #11/#14, §5 #31 | Không có middleware kiểm schema lúc chạy: `testkit/contract.Middleware` chỉ dùng trong test (`rbac/matrix_test.go:31`, `me_test.go:98`). Go chỉ sinh model (`go/api/coreapi/gen.sh`), không có strict server. zod viết tay (`webkit-app/src/pages/auth/*`, `i18n/zodVi.ts`). `/api/docs` đã gộp spec (`core/system/docs.go:134`) nhưng chưa có changelog | Đưa validator kin-openapi (đã có trong testkit) vào chuỗi production, chỉ kiểm body request và bật theo cấu hình. Sinh zod từ OpenAPI (openapi-zod-client/orval) vào `schema.zod.ts` | L |
| 9 | OPS-02, §2 #19 | Access log không có `user_id` vì `AccessLog` chạy ngoài auth middleware và đọc actor từ ctx ngoài (`go/internal/platform/middleware/middleware.go:169-171`; chuỗi ở `go/webkit/serve.go:46-58`). Log cũng thiếu trường `module` | Đặt một holder có thể sửa vào ctx ở `AccessLog`, để `auth.Middleware` ghi actor và router ghi tên module vào đó | S |
| 10 | CSV-01 | Dữ liệu nhập (`core.import_rows`) còn tới 48 giờ: hết hạn sau 24 giờ, rồi bị xoá sau thêm 24 giờ (`dataio.go:599-631`; `queries/dataio.sql:55-56`). Spec: "file xóa sau 24 giờ" | `PurgeImportRows` dùng `expires_at < now` thay vì `purgeBefore` | S |
| 11 | UI-07, §5 #13, UI-01/§5 #2, UI-05/§5 #25/#27 | Hộp so sánh 412 chỉ có ở trang Hệ thống (`AdminSystemPage.tsx:123,198`); RoleDetail/Bindings chỉ hiện chữ (`RoleDetail.tsx:71`, `BindingsSection.tsx:73`). Cảnh báo rời trang chỉ dùng `beforeunload` (`webkit-ui/src/components/Form.tsx:100-108`), không chặn điều hướng nội bộ. Trạng thái thu gọn sidebar chỉ lưu `localStorage` (`AppShell.tsx:171,190`). Kiểm AA chỉ lúc chạy; vẫn 3 mức bóng (`tokens.css:69-71`) | Dùng `Conflict412Dialog` trong `FormDialog`/`FormPage` chung; `useBlocker` của TanStack Router; đưa `sidebar_collapsed` vào `PATCH /me/preferences`; viết script `check:contrast` cho `--wk-primary`/brand; gộp còn 2 mức bóng | M |
| 12 | 10.3 (×3 T), SEC-30, 10.4 | HEAD chưa có changesets, CHANGELOG, ma trận tương thích, README gốc, quy trình `// Deprecated:` + Deprecation/Sunset (A43). Agent khác đang làm (file chưa commit, không tính) | Commit các file đang làm. Thêm middleware `Deprecation`/`Sunset` theo `x-deprecated` trong OpenAPI, kèm metric | S–M |
| 13 | 9.1, 9.3, A68, Schemathesis | Test quyền chưa sinh kịch bản 401/403/2xx/404 từ x-permission (`go/testkit/xpermission.go` chỉ so khớp tĩnh). Schemathesis chạy thật chỉ khi gọi tay hoặc gắn label, có `continue-on-error` (`ci.yml:446-452`); job bắt buộc chỉ nạp spec (`ci.yml:201-204`). Chưa có bước cập nhật Argo CD. Testkit Go chưa có fixture nhóm/quyền, chưa dùng testcontainers | Sinh bảng test từ `RouteInfo` × vai trò dùng `testkit.NewWithDB`; cho Schemathesis chạy trong CI trên mỗi PR (giới hạn ví dụ), bỏ `continue-on-error` | M |
| 14 | IAM-11 | Chưa có danh sách token không dùng quá N ngày | Job hằng ngày đánh dấu token có `last_used_at < now-N` và đưa vào danh sách xử lý (trang Hệ thống) | S |
| 15 | A34/A62, A50, A26, A19, A35 | 304 chỉ ở `/settings` (`etag.CheckIfNoneMatch` không có nơi gọi khác); không có `fields`/`expand`; `read_only_field` chỉ ở notify; Accept-Language chỉ áp cho lỗi | Gọi `etag.CheckIfNoneMatch` ở mọi GET theo id; thêm `fields` vào `ServeList` | M |
| 16 | OPS-03, OPS-08 | Binary mặc định `migrate.on_start=true` (`go/platform/config/config.go:278`; Helm đặt false). Dashboard chưa có panel SLO hay ngân sách lỗi, dù đã có alert burn-rate | Mặc định false khi `deploy_env=production`; thêm panel "Availability 30d / Error budget còn lại" | S |
| 17 | AUD-07 (theo DECISIONS) | `object_lock` vẫn là giá trị hợp lệ trong spec 8.1 nhưng bị bỏ qua, và hệ thống dùng `hash_chain` (`config.go:183-184`). Đây là quyết định của chủ dự án, nhưng vẫn chấm theo spec | Làm sau, qua `FileStore` S3 Object Lock, như DECISIONS đã nêu | L |

Ghi chú về các quyết định có chủ đích. Chấm theo spec; quyết định có hợp lý hay không là việc của chủ dự án.
- **SCIM không khoá tài khoản cục bộ** (DECISIONS 2026-12-12, `TestEXT_M4_SCIMSourceScope`): SSO-10 vẫn Đ, vì spec SSO-10/IAM-03 nói về user do IdP quản lý. Hệ quả vận hành (phải khoá tay) cần đưa vào runbook.
- **`tamper_evidence: none`** mặc định trong Helm: đúng giá trị mặc định của spec 8.1, nên không trừ điểm.
- **`object_lock` hoãn**: AUD-07 giữ MP.
- **Lô không có If-Match**: hạ A54 và checklist #10 (xem R1).

---

## (c) Hồi quy và hiệu chỉnh

### Hồi quy (mục bị hạ do code mới)

| # | Mục | v3 → v4 | Bằng chứng |
|---|---|---|---|
| R1 | A54 "If-Match mọi thao tác thay đổi", checklist #10 | Đ → MP | Đợt J thêm 8 custom method lô sửa đối tượng đã có mà không có If-Match (`api/core.openapi.yaml:2012` "không dùng If-Match"; `go/platform/batch/batch.go`; DECISIONS J1). Spectral không bắt được (`checkOperationRules.js:227` bỏ qua `:method` ở mức collection) |

Không tìm thấy hồi quy build hay test: 42 gói Go và 229 test web đều pass; Spectral, Helm và bundle đều ổn. Việc chuyển gói sang `go/internal` (L5) không làm hỏng import của `examples/`, `tools/` hay `docs/guides` (grep đường dẫn cũ rỗng; `TestL_X8_*` pass).

### Hiệu chỉnh (v3 chấm sót, không phải hồi quy)
- **AUD-05 Đ → MP**: phần "đẩy bản sao ra kho log ngoài qua outbox" chưa bao giờ được làm. Code ở commit `042bd33` (thời điểm v3) cũng chỉ publish mà không có consumer. Các vế còn lại của AUD-05 (bảng tách, quyền DB, partition bằng role migrate) vẫn đạt.

### Hồi quy hành vi mà v3 nêu: đã khắc phục
- `GET /users/{id}` cho phép "chính mình" trở lại (`go/internal/core/iam/users.go:599-605`; `TestH5_GetUserSelfOrManage`).
- `GET /role-bindings` cho phép "binding của chính mình" trở lại (`go/internal/core/rbac/component.go:164-165`, `handlers.go:470`).

### Phát hiện nhỏ (không đổi điểm)
- Migration `go/internal/migrations/core/202612141000_notify_wakeup.sql` mang ngày **2026-12-14**, sau ngày commit (12-12). Goose đang bật `WithAllowOutofOrder(true)` (`migrations/up.go:30`) nên chưa lỗi, nhưng thứ tự file sẽ gây nhầm cho migration viết sau. Nên đổi thành `202612120905_*` trước khi phát hành.
- `go/platform/batch` (gói public thứ 16) chưa có test đơn vị riêng; chỉ được kiểm gián tiếp qua `iam/users_batch_test.go`.
- `RunRetention` có SQL tay ngoài `store/` (`dataio.go:605`); CLI `rotate.go` cũng vậy. Không trái spec, nhưng lệch CONVENTIONS.

---

## (d) Kiểm lại mọi mục v3 là MP/T (109 mục)

Đường dẫn Go tính từ `go/internal/core/` nếu không ghi khác; web tính từ `web/packages/`.

### Mục 2
| # | Hạng mục | v3 | v4 | Bằng chứng v4 |
|---|---|---|---|---|
| 9 | shadcn/Radix | MP | MP | Radix chỉ có Dialog/DropdownMenu/Tabs/Toast/Tooltip (`webkit-ui/package.json:25-29`); Select/Checkbox native; không có registry |
| 11 | RHF + zod sinh từ OpenAPI | MP | MP | zod viết tay (`webkit-app/src/pages/auth/LoginPage.tsx`, `i18n/zodVi.ts`); `scripts/gen-api.mjs` không sinh zod |
| 14 | oapi-codegen | MP | MP | `go/api/coreapi/gen.sh` chỉ sinh model |
| 19 | Prometheus/slog/OTel | MP | MP | Đã có metric job, login fail, audit (`platform/metrics/app.go:15-40`). `user_id` vẫn không vào access log (gap #9) |

### Mục 3
| Mã | v3 | v4 | Bằng chứng v4 |
|---|---|---|---|
| AUTH-15 | MP | **Đ** | `auth/middleware.go:154` cờ tắt thì mọi Bearer 401; `TestAUTH15_FlagOffRejectsIssuedTokens` (`auth/apitokens_feature_flag_test.go:12`) |
| IAM-11 | MP | MP | Khoá tự động có (`iam/service.go:284-321`); chưa có danh sách token không dùng |
| RBAC-06 | MP | MP | gap #7 |
| AUD-02 | MP | MP | Đọc bị từ chối không còn audit (`webkit/router.go:340-347`, `TestAUD02_DeniedReadsNotAudited`). Lệnh ghi bị handler từ chối vẫn không audit (gap #1) |
| AUD-04 | MP | MP | gap #6 |
| AUD-05 | Đ | **MP** (hiệu chỉnh) | gap #3 |
| AUD-07 | MP | MP | `platform/config/config.go:183-184` cảnh báo rồi dùng hash_chain; DECISIONS hoãn object_lock |
| NTF-02 | MP | **Đ** | `auth/notice.go` + nơi gọi `me/me.go:597,627,727,758`, `auth/login.go:447,509,595,704`; loại `security.*` bắt buộc (`notify/notify.go:134-136,542-547`); `TestNTF02_SecurityNoticeSMTPOptional` |
| CSV-01 | MP | MP | gap #10 |
| SET-01 | MP | **Đ** | Tuỳ chọn lưu trên server: `webkit-core/src/prefs/userPrefs.tsx`, `prefs/tableLayouts.ts:2,51`, `PersonalSettingsPage.tsx:522`; `localStorage` chỉ làm cache |
| PLT-01 | MP | MP | Chuỗi đủ trừ bước kiểm schema (gap #8) |
| PLT-06 | MP | MP | Đã có PG limiter tuỳ chọn; mặc định vẫn memory (gap #5) |
| PLT-07 | MP | MP | `/api/docs` đã gộp spec (`system/docs.go:45,134`; `TestL_X5_*`); không sinh server |
| OPS-02 | MP | MP | Đã có dashboard (`deploy/helm/webkit/files/dashboard.json`); log thiếu user_id/module |
| OPS-03 | MP | MP | `config.go:278` mặc định true (Helm false) |
| OPS-04 | MP | **Đ** | `webkit/app.go:204,252` chờ mọi Runner (tối đa 30 s) trước khi đóng pool; `TestEXT_W5_D1_ServeWaitsForRunnersThenCloses` |
| OPS-06 | MP | **Đ** | `webkit/rotate.go:66` + CLI `rotate-keys`; keyring có phiên bản (`platform/keys/keyring.go:2`); `TestEXT_OPS06_RotateKeys` |
| OPS-07 | MP | **Đ** | `docs/runbook.md:44-55, 80-137` (CNPG `ScheduledBackup` hằng ngày, khôi phục PITR, diễn tập theo quý) |
| OPS-08 | MP | MP | Có alert burn-rate (`prometheusrule.yaml:63,75`); dashboard chưa có panel SLO |
| OPS-09 | MP | **Đ** | runbook mục 4 và 8: WAL mã hoá AES256 ra object store, RPO ≤ 15 phút, khôi phục theo thời điểm |
| PRIV-05 | MP | MP | Danh bạ trả email cho mọi user (`iam/users.go:56-80`, IAM-10) |
| UI-01 | MP | MP | Sidebar chỉ lưu `localStorage` (`webkit-app/src/shell/AppShell.tsx:171,190`) |
| UI-02 | MP | **Đ** | Thu hồi binding (`pages/admin/rbac/BindingsSection.tsx:103`); chi tiết nhóm/SA (`pages/admin/groups/*`, `service-accounts/*`); vòng đời user, mẫu email, job (I2a–I2c). IdP chỉ đọc + `:test` đúng với spec (spec chỉ có GET + `:test`, dòng 2148-2152) |
| UI-05 | MP | MP | Không đổi (gap #11) |
| UI-06 | MP | **Đ** | `webkit-ui/src/components/DataTable.tsx:25,206,225-286` (ẩn/hiện, thứ tự, độ rộng, ghim, lưu server theo `tableId`); chọn tất cả kết quả lọc + thanh hành động lô (:579-592, 739-748); sửa tại ô (:164); phân trang server (K4 F7) |
| UI-07 | MP | MP | gap #11 |
| UI-08 | MP | **Đ** | `webkit-core/src/api/client.ts:289` (401), `:317-340` (429 chờ Retry-After, tối đa 2 lần / 30 s), `:340` (503); `api/rateLimit.test.ts` |
| UI-09 | MP | MP | Không có thay đổi đáng kể; còn chuỗi cứng |
| UI-10 | MP | **Đ** | Phím tắt `?` (`shell/ShellDialogs.tsx:32`), Ctrl+K, `/`; axe Storybook trong CI (`ci.yml:66-71`) + axe e2e |

### Mục 4
| Hạng mục | v3 | v4 | Bằng chứng |
|---|---|---|---|
| 4.1 Không import chéo | MP | MP | `.golangci.yml` không có depguard; `apisurface` chỉ chặn code ngoài `go/` import `go/internal` |
| 4.2 Trùng route báo lúc build | MP | MP | Chỉ kiểm lúc chạy (`webkit-core/src/modules/defineModule.ts`) |
| 4.2 Lint examples/ | MP | MP | `web/package.json:15` `eslint packages apps tests` |

### Mục 5
| # | v3 | v4 | Bằng chứng |
|---|---|---|---|
| 2 Sidebar nhớ theo user | MP | MP | như UI-01 |
| 8 4 mục quản trị + thao tác | MP | **Đ** | như UI-02 (nhóm, SA, RBAC sửa/xem trước dry_run/xoá, binding sửa hạn/thu hồi, audit chi tiết, mẫu email, job) |
| 13 Form/412 | MP | MP | gap #11 |
| 25 Kiểm AA lúc build | MP | MP | `web/scripts/` không có kiểm tương phản |
| 27 2 mức bóng | MP | MP | `tokens.css:69-71` có 3 mức |
| 30 Bảng | MP | **Đ** | như UI-06 |
| 31 Form zod sinh | MP | MP | như §2 #11 |
| 32 Ngôn ngữ | MP | MP | không đổi |
| 33 axe Storybook + e2e | MP | **Đ** | `ci.yml:66-71` (`storybook:build` + `test:storybook-a11y`), job `test-contract` axe e2e |

### Mục 6
| Mã | v3 | v4 | Ghi chú |
|---|---|---|---|
| 09 | MP | MP | hidden_count (gap #7) |
| 11 | MP | MP | denylist (gap #6) |
| 13 | MP | MP | Không đổi: kiểm UTF-8 (`dataio/http.go:134`), xuất có `attachment` |
| 17 | MP | MP | Không đổi |
| 19 | MP | MP | Không đổi |
| 24 | MP | MP | Có cosign sign/attest + kiểm giấy phép (`ci.yml:323-326, 398-403`); cụm chưa có policy kiểm chữ ký |
| 26 | MP | MP | Đã kiểm link email theo base_url (`notify/links.go`); SPF/DKIM/DMARC là việc hạ tầng |
| 27 | MP | MP | gap #2 |
| 29 | MP | MP | ZAP có; pentest là quy trình |
| 30 | MP | MP | Không có README ở HEAD (gap #12) |

### Mục 7, 8, 9, 10
| Hạng mục | v3 | v4 | Bằng chứng |
|---|---|---|---|
| 7.2 bảng lõi | MP | MP | không đổi |
| 7.4 giữ và xoá | MP | MP | không đổi; liên quan CSV-01 |
| 8.1 Khoá có tác dụng | MP | MP | `features.api_tokens` đã có tác dụng. Còn: `audit.forward` chỉ dùng như cờ bật/tắt, đích không dùng (gap #3); `object_lock` |
| 9 Schemathesis | MP | MP | Job thật `contract-fuzz` chỉ chạy khi gọi tay hoặc gắn label, có `continue-on-error` (`ci.yml:446-452`) |
| 9.3 Các bước CI | MP | MP | Đã thêm typecheck/check:api/knip (`ci.yml:57-64`), storybook+axe (:66-71), budget (:181), e2e-real (:226). Còn thiếu: Schemathesis bắt buộc, test quyền sinh tự động, cập nhật Argo CD |
| 9.4 Metric | MP | MP | Đủ request/độ trễ/pool/job/login fail (`platform/metrics/*.go`); thiếu outbox audit |
| 9.4 Cảnh báo | MP | MP | Có 5xx, p95, job, login, cert TLS (`prometheusrule.yaml:15-111`); thiếu outbox audit |
| 9.1 testkit | MP | MP | Có đếm SQL (`go/testkit/querycount.go`, `TestSpec92_SQLPerRequestBudget`) và contract middleware; thiếu fixture nhóm/quyền, testcontainers |
| 9.1 Test quyền sinh từ x-permission | MP | MP | gap #13 |
| 9.1 e2e/axe | MP | **Đ** | `web/e2e/real/app.spec.ts` (browser → Go → Postgres, đăng nhập TOTP thật), job `e2e-real` (`ci.yml:226`); 2 spec mock + axe. Chạy thật: CXM (theo K3) |
| 9.1 Storybook | MP | **Đ** | `ci.yml:66-71` build + axe theme sáng/tối |
| 9.4 Backup | MP | **Đ** | như OPS-07 |
| 10.2 internal/ | MP | **Đ** | Gói public giảm từ 51 xuống 15 (nay 16, thêm `platform/batch`); phần còn lại chuyển vào `go/internal`; danh sách cho phép trong `go/internal/apisurface` (`TestL_X8_PublicPackagesAreAllowListed`, `TestL_X8_OutsideCodeUsesPublicSurfaceOnly`); `docs/guides/public-api.md` |
| 10.3 changesets | T | T | không có ở HEAD (đang làm, chưa commit) |
| 10.3 Deprecated/Sunset | T | T | grep `// Deprecated:`, `Sunset` trong Go: rỗng |
| 10.3 Ma trận tương thích | T | T | không có ở HEAD |
| 10.4 examples/hello | MP | MP | build + test trong `go test ./...`; không có e2e riêng |

### Tab Chuẩn API
| # | v3 | v4 | Bằng chứng |
|---|---|---|---|
| A01 | MP | MP | như §2 #14 |
| A05 | MP | MP | `/email-templates/{code}/{locale}` |
| A15 | MP | MP | DELETE /groups (spec mâu thuẫn) |
| A19 | MP | MP | `read_only_field` chỉ ở `notify/http.go:224` |
| A25 | MP | MP | không đổi |
| A26 | T | T | không có expand |
| A31 | MP | **Đ** | như AUTH-15 |
| A34 | MP | MP | 304 chỉ ở settings |
| A35 | MP | MP | không đổi |
| A36 | T | **Đ** | `go/internal/platform/csvlist/csvlist.go` (gọi lại handler JSON, tối đa 5.000 dòng, 413 gợi ý /exports, chống công thức :229-232, audit `dataio.export.sync`); `webkit/serve.go:67-76`; `TestEXT_CSV02_AcceptTextCSV` |
| A41 | MP | MP | RateLimit header chỉ ở API thường |
| A43 | T | T | không có |
| A49 | MP | MP | không đổi |
| A50 | T | T | `fields` bị xoá khỏi query (`csvlist.go:102`), không được hỗ trợ |
| A51 | MP | MP | không đổi |
| A53 | MP | MP | gap #7 |
| A56 | MP | MP | Body không phải JSON được băm theo luồng, trần 11 MB (K2 W4). Hành vi lúc chạy: CXM |
| A57 | MP | MP | 3 op 202 gửi email vẫn là ngoại lệ `x-no-location`, chưa ghi vào spec |
| A58 | MP | **Đ** | `go/platform/batch/batch.go:55-65,174-183` (tối đa 200, all_or_nothing mặc định, 422 `batch_failed` kèm `errors[]` theo id, savepoint); `TestJ_RoleBindingsAndGroupMembersBatch`, `TestJ_UsersBatchFilterMode` |
| A62 | MP | MP | 304 |
| A64 | MP | MP | gap #5 |
| A65 | MP | MP | đếm theo `page_size` |
| A66 | MP | **Đ** | Mọi endpoint của spec có trong OpenAPI (script); route ↔ OpenAPI khớp (`TestRBAC07_XPermissionMatchesRouter` pass); nhánh "chính mình" đã khôi phục (xem c) |
| A68 | MP | MP | `TestRBAC03_CoreRoleMatrix` chỉ kiểm vai trò mặc định, không phải ma trận vai trò × endpoint |
| A69 | T | **MP** | Đã gộp `/api/docs` (`system/docs.go:134`, `TestL_X5_MergeInventoryExample`); chưa kiểm schema lúc chạy, chưa có changelog |
| A54 | Đ | **MP** | Hồi quy R1 |

### Mục 11 — checklist
| # | v3 | v4 | Ghi chú |
|---|---|---|---|
| 4 Brand + kiểm tương phản | MP | MP | như §5 #25 |
| 8 Lọc trong SQL, chỉ đếm | MP | MP | hidden_count |
| 9 Audit cùng tx, đã che | MP | MP | denylist + gap #1 |
| 10 version + If-Match | Đ | **MP** | Hồi quy R1 |
| 11 Migration chỉ mở rộng | MP | MP | không đổi |
| 12 Handler idempotent | MP | MP | không đổi |
| 13 Trang từ mẫu, 4 trạng thái | MP | MP | không đổi |
| 15 Khoá i18n; axe | MP | **Đ** | `check:i18n` pass; axe Storybook + e2e trong CI |
| 16 CI đủ bước và xanh | MP | MP | như 9.3 |
| 18 Dashboard/cảnh báo/backup | MP | **Đ** | `templates/grafana-dashboard.yaml`, `prometheusrule.yaml`, runbook mục 8–10 |
| 20 Kiểm thử SSO | MP | MP | không đổi |
| 22 Super admin dùng passkey | MP | MP | không bắt buộc |
| 24 Pentest/DAST | MP | MP | không đổi |
| 25 SEC-18..23, WAL | MP | MP | không đổi |

---

## (e) Kiểm tra hồi quy ngẫu nhiên trên 30 mục v3 là Đ

Tập trung vào phần L5 chuyển vào `go/internal`, đợt lô J, các bản sửa bảo mật K1/K5 và hiệu năng P1. **Kết quả: 29 giữ Đ, 1 hạ (A54).**

| # | Mục | Kết quả | Bằng chứng |
|---|---|---|---|
| 1 | §2 #2 Một binary API + SPA | Đ | `go/webkit/serve.go:129-131` |
| 2 | §2 #5 sqlc (sau L5) | Đ | `go/internal/core/*/sqlc.yaml`, store biên dịch; SQL tay mới ở `dataio.go:605` (nhỏ) |
| 3 | §2 #21 create-webkit-app (sau L5) | Đ | `TestL_X8_OutsideCodeUsesPublicSurfaceOnly`; grep đường dẫn cũ `go/core/` trong `tools/`, `examples/`, `docs/guides`: rỗng |
| 4 | 4.1 Route thiếu quyền thì không khởi động | Đ | `go/webkit/router.go`; `Router.Batch` yêu cầu `:batch<Action>` (`router.go:48-51`) |
| 5 | 4.1 Schema riêng / guard | Đ | `go/internal/migrations` ok (guard viết lại, TestEXT_X11, R2-S5) |
| 6 | 4.1 Audit.InTx | Đ | lô: một tx + savepoint, `audit.WithBatchID` (`batch.go:313,379`) |
| 7 | RBAC-04 chống leo thang | Đ | `rbac/handlers.go:706-716` + checkGrantCap; lô kiểm quyền theo scope từng đối tượng (`batch.go:452-460`); `TestEXT3_R2S2_NoSelfGrantViaGroupOrSA` |
| 8 | RBAC-07 x-permission | Đ | `go/testkit` ok (gồm 10 endpoint lô) |
| 9 | IAM-09 không mất super admin cuối | Đ | `iam/service.go:213,233`; `TestJ_UsersBatchDisableSelfSuperAdminAndAudit` |
| 10 | IAM-02 mời hàng loạt tất cả hoặc không | Đ | `iam/users.go:403`; `TestP_P3b_BatchInviteBatched` |
| 11 | AUTH-04 khoá đăng nhập trong Postgres | Đ | `auth/throttle.go`; gói auth ok |
| 12 | AUTH-08 CSRF + Origin | Đ | `auth/middleware.go:104-118` |
| 13 | A30 token không gọi /auth, /me | Đ | `auth/middleware.go:158-159` |
| 14 | A55 Idempotency-Key | Đ | `platform/idempotency/idempotency.go:222-224,295` (không lưu /auth) |
| 15 | A45 405 + Allow | Đ | `internal/platform/httpx/httpx.go:205-206` |
| 16 | SEC-02 CSP | Đ | `internal/platform/middleware/middleware.go:204` |
| 17 | SEC-14 tách role migrate | Đ | `helm template`: Deployment không có URL migrate, `envFrom` |
| 18 | 7.3 tên migration | Đ | dạng `YYYYMMDDHHMM`; lưu ý ngày tương lai `202612141000` |
| 19 | 7.3 CronJob partitions | Đ | `templates/cronjob-partitions.yaml` render |
| 20 | 9.2 bundle | Đ | 147,48 KB ≤ 152 |
| 21 | 9.4 Helm 2 replica, PDB, NetworkPolicy | Đ | `helm template` |
| 22 | A46/A48 phân trang keyset + HMAC | Đ | `go/platform/pagination` ok; L1 `ServeList` dùng chung |
| 23 | A12 201 + Location | Đ | Spectral 0 lỗi, `x-no-location` 4 |
| 24 | A54 If-Match | **MP** | hồi quy R1 |
| 25 | A59/A61 problem+json, danh mục mã | Đ | thêm `batch_too_large`, `batch_failed` (`internal/platform/errors/errors.go:52-53`; OpenAPI :6526) |
| 26 | CSV-04 chống CSV injection | Đ | `csvlist.go:229-232`, `dataio.go:318` |
| 27 | SSO-10 SCIM active=false | Đ | Giới hạn ở `scim_managed` theo DECISIONS, đúng phạm vi SSO-10 (`TestEXT_M4_SCIMSourceScope`) |
| 28 | SSO-11 tài khoản khẩn cấp | Đ | nay có test `auth/breakglass_login_test.go` |
| 29 | §5 #18 xác nhận nêu số lượng | Đ | thanh lô hiện `allMatchingCount` (`DataTable.tsx:739`); test `bulk-actions.spec.ts` |
| 30 | 4.2 eslint boundaries / slot | Đ | `npm run lint` pass |

---

## (f) Tuyên bố của agent không đúng hoặc chưa đủ

| Nguồn | Tuyên bố | Thực tế |
|---|---|---|
| I1 | "AUD-02: chỉ ghi thao tác ghi" | Đúng ở router; lệnh ghi bị từ chối trong handler (role-binding, member) vẫn không audit |
| I3 | "dashboard + alert" đủ 9.4 | Không có metric/alert outbox audit (I1 gỡ vì "không có audit outbox"), nhưng spec yêu cầu outbox (AUD-05) |
| K2 S4 | "Limiter Postgres cho route nhạy cảm" | Chỉ khi đặt `limits.rate_limit_store=postgres`; Helm mặc định `memory` |
| DECISIONS J1 | "Không có If-Match theo từng đối tượng trong lô" | Trái spec 5.1; Spectral không bắt được |
| K3 | "Job schemathesis" | Chỉ là job tuỳ chọn, có `continue-on-error`; job bắt buộc chỉ nạp spec |
| `docs/runbook.md:76` | "Log JSON có `user_id`, `module`" | Access log không có `user_id` (actor nằm ở ctx trong) và không có `module` |

---

## Phụ lục: chưa xác minh
- CXM: e2e Playwright (mock và thật), `storybook:build` + axe, `golangci-lint`, k6/soak (`docs/PERF.md`), schemathesis live, Idempotency với upload > 1 MB. Hạ tầng: SEC-01, 07, 28; checklist #26.
- Mockup `Mockup giao diện chuẩn webkit.html` là file đóng gói (manifest nén), không đọc được dạng văn bản. Phần giao diện đối chiếu qua `docs/ui-mockup-notes.md`, `docs/ui-mockup-gap.md` và code; không chụp ảnh so sánh trong phiên này.
