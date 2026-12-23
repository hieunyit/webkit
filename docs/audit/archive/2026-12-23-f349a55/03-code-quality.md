# 03 — Code Quality Review (Go + TypeScript)

Agent: 03-code · Prefix: CODE · Commit: `f349a55` (branch `master`)

## 1. Phạm vi & phương pháp

- **Đã đọc/quét (read-only):** Go thủ công `go/**`, `cmd`, `examples`, `tools`, `plugins` (258 file non-test, loại file có header `DO NOT EDIT`/`Code generated`: sqlc `store/*`, `coreapi`, `coreserver`); TS `web/packages/**` + `web/apps/demo` (159 file non-test/story/generated, loại `schema.zod.ts` sinh từ OpenAPI). Đọc sâu: `iam/users.go`, `rbac/handlers.go`, `storage/service.go`, `auth/{login,session,service}.go`, `plugins/listen.go`, `createApp.tsx`, `client.ts`, và `docs/DECISIONS.md` (để không coi quyết định có chủ đích là lỗi).
- **Metric (script awk/grep trong scratchpad, không build/test):**
  - *Độ dài hàm*: số dòng giữa `^func ` và `^}` ở top level (closure lồng không tách riêng).
  - *Cyclomatic proxy*: 1 + số dòng bắt đầu bằng `if/for/case/select` + số toán tử `&&`/`||` trong thân hàm (xấp xỉ, không phải công cụ gocyclo; sai số ±20%).
  - *Nesting*: số tab lớn nhất của một dòng trong hàm.
  - TS: độ dài hàm/component top-level theo `^function … ^}`.
- **Giới hạn:** không chạy `go vet`/golangci/eslint/tsc nên không xác nhận được cảnh báo linter; không đo coverage; không đọc hết 83k dòng Go, nên finding dựa trên metric + mẫu đại diện. Các con số "ước lượng" được đánh dấu.

## 2. Tóm tắt

- Chất lượng tổng thể **tốt hơn mặt bằng** cho một codebase do agent sinh ra: ranh giới package rõ, lỗi dùng `apierr`/`httpx.Fail` thống nhất, 145 `fmt.Errorf(%w)` + 106 `errors.Is/As`, goroutine nền đi qua `Deps.Go`/WaitGroup, panic chỉ ở lỗi lập trình/khởi tạo.
- TS rất sạch về type: **0** `: any`, **0** `@ts-ignore`/`@ts-expect-error`, **0** TODO, chỉ 1 `eslint-disable` (có lý do).
- Nợ kỹ thuật tập trung ở: (1) **file/hàm "thần"** trong core (HTTP handler + nghiệp vụ + SQL trong cùng `Service`), (2) **hàm dài kiểu đoạn mã tuần tự** (37 hàm >100 dòng, 120 hàm >60 dòng), (3) **copy-paste helper có liên quan bảo mật** (`containsPattern` ×3), (4) **nuốt lỗi** (`_ =` 277 chỗ; ~32 `_ = json.Unmarshal`), (5) **bình luận/tên file gắn mã ticket review** (≈271 comment, ~200/288 test file), (6) TS: `createApp` 634 dòng và `as any` quanh router.
- Không có Critical/High. 2 Medium, còn lại Low/Info.

## 3. Điểm mạnh (có bằng chứng)

- **Fail-closed & ghi lý do rõ trong code:** `dataio/restriction.go:37` `_ = json.Unmarshal(raw, &r) // unreadable: withTokenRestriction fails closed` — việc bỏ qua lỗi có chú thích và có hành vi an toàn đi kèm.
- **Wrapping lỗi nhất quán:** 145 `%w`; `sendAlert` (`auth/login.go:140-145`) log lỗi gửi mail thay vì nuốt — mẫu tốt.
- **Panic có kỷ luật:** 7 vị trí, đều là programmer error/khởi tạo (`validate.go:71 "want a pointer to a struct"`, `migrations/embed.go:16`). Không `log.Fatal`; `os.Exit` chỉ ở `main`/tool (`app.go:167`, `genbloom`).
- **Biến toàn cục hầu hết là bảng hằng bất biến** (`allowedAlgs`, `coreMatrix`, `inlineTypes`); phần mutable có đồng bộ: `sync.Map` (`audit/redact.go:105`, `settings/schema.go:151`), `atomic` (`pagination.go:23`), channel giới hạn (`auth/password.go:31`).
- **Chống `context.Background()` rò rỉ:** các chỗ dùng đều có timeout và nằm ở shutdown/watchdog (`serve.go:43`, `app.go:326`), không nằm trong request path; dùng `context.WithoutCancel` đúng chỗ (`iam/batch.go:83`).
- **TS type-safety:** `client.ts:401-409` thu hẹp `csrf_token` bằng `typeof`, không cast liều; zod sinh từ OpenAPI (`schema.zod.ts` header "KHÔNG sửa tay") tránh drift type FE/BE.
- **Facade public API mỏng** (`go/platform/httpx/httpx.go:31` ủy quyền `impl.`) để bề mặt công khai ổn định, có test chặn `apisurface`.

## 4. Findings

### [CODE-01] Handler HTTP + nghiệp vụ + transaction dồn trong một `Service`/file cực lớn
- Severity: Medium · Priority: P2 · Confidence: High · Status: Confirmed
- File: `go/internal/core/iam/users.go` (1589 dòng, 31 hàm) · `rbac/handlers.go` (1108) + `rbac/service.go` (1048) · `audit/audit.go` (1201, 49 hàm) · `jobs/jobs.go` (1169, 45 hàm) · Component: core
- Evidence: `iam/users.go` trộn parse filter (`:136 parseUserFilter`), invite (`:300 validateInviteInput`, `:395 insertInvitedUserTx`), 12+ `handle*` (`:459 handleInviteUser` … `:1539 handleUserOwnerships`), vòng đời user (`:1096 disableUserIn` 115 dòng) trong cùng `(s *Service)`. `handleCreateBinding` (`rbac/handlers.go:605`, 195 dòng) làm decode, authz, validation từng field, tx, notify, audit trong một hàm.
- Root cause: spec là nguồn chân lý, handler viết tay (DECISIONS 2026-12-16 "ADR: spec là nguồn chân lý, handler không sinh từ spec" — *có chủ đích*), nhưng không tách tầng handler↔service.
- Impact: khó đọc/ khó test đơn vị phần nghiệp vụ không qua HTTP; merge conflict cao ở file nóng; vi phạm SRP.
- Recommendation: tách **trong cùng package** (không đổi public API): `users_http.go` / `users_invite.go` / `users_lifecycle.go`; giữ thân handler mỏng (decode → gọi hàm service trả `error` → `httpx.Fail`). Làm dần theo file bị sửa nhiều nhất, không big-bang.
- Alternative: chỉ tách file (di chuyển thuần túy, 0 thay đổi hành vi) trước, tách hàm sau.
- Effort: M (theo file) · Breaking change: No
- Verification: `go test ./go/internal/core/...` xanh; diff chỉ là di chuyển; `apisurface` test không đổi.

### [CODE-02] Hàm quá dài / phức tạp tập trung ở một số điểm nóng
- Severity: Medium · Priority: P2 · Confidence: High (metric) / Medium (mức tác hại) · Status: Confirmed
- Evidence (xem bảng §4.1): 37 hàm >100 dòng; top: `storage/service.go:204 nsStore.Put` 200 dòng; `config.go:347 Validate` 198 dòng/cc≈108; `pluginlint.go:452 run` 196/cc≈87; `audit/dynamic.go:243 Query` 191; `query/filter.go:92 Parse` 186; `batch/batch.go:438 run[P]` 183 (nesting 6); `sso/sso.go:379 login` 177/cc≈59; `webkit/serve.go:32 serve` 171.
- Root cause: logic tuần tự có nhiều bước bảo mật/quota/khóa dồn trong một hàm; comment dài thay cho việc đặt tên bước. `nsStore.Put` xen reservation, lock namespace, SQL inline và quản lý state `pending` (`service.go:204-260`).
- Impact: tăng rủi ro hồi quy ở vùng nhạy cảm (quota, SSO login, batch). `config.Validate` thì **ít đáng lo**: là danh sách `if` phẳng (nesting 4), cc cao do đếm điều kiện chứ không phải luồng phức tạp.
- Recommendation: ưu tiên tách `nsStore.Put`, `sso.login`, `batch.run`, `audit.Query` thành các bước đặt tên (`reserve`, `insertPending`, `commit`…). Bỏ qua `Validate`, `lexSQL`/`checkObjectLists` (lexer/rule table dài một cách tự nhiên) trừ khi sửa thường xuyên.
- Effort: M–L · Breaking change: No
- Verification: test hiện có (+race) xanh; thêm bộ benchmark/test hành vi trước khi tách `Put` (quota là vùng bug khó thấy).

### [CODE-03] Helper escape LIKE trùng lặp 3 (+1) bản — liên quan bảo mật
- Severity: Low · Priority: P2 · Confidence: High · Status: Confirmed
- File: `rbac/dynamic.go:280`, `iam/dynamic.go:379`, `search/search.go:628` (giống hệt); biến thể thứ tư `platform/query/filter.go:438 escapeLike`.
- Evidence: cả ba `containsPattern` là `"%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s) + "%"`, comment ghi "EXT M9" (sửa lỗ hổng `q=%%%` liệt kê toàn bộ user).
- Root cause: package `go/internal/core/*` không dùng chung helper; mỗi nơi chép lại bản vá.
- Impact: một bản vá sau này (ví dụ thêm ký tự escape) dễ bỏ sót 1/4 nơi → tái mở lỗi enumeration. Cũng trùng `newID()` ×3 (`iam/service.go:450`, `rbac/pagination.go:50`, `sso/scim.go:963`) và `filterHash` wrapper ×3.
- Recommendation: gom về một hàm ở `go/internal/platform/…` (hoặc dùng `query.escapeLike` xuất nội bộ) + test bảng chung.
- Effort: XS · Breaking change: No · Verification: test escape hiện có ở 3 package còn xanh; grep không còn bản sao.

### [CODE-04] Nuốt lỗi bằng `_ =` — một số chỗ làm mất tín hiệu vận hành
- Severity: Low (có 1–2 chỗ đáng sửa) · Priority: P2 · Confidence: High (vị trí) / Medium (tác động) · Status: Confirmed
- Evidence: 277 dòng `_ =`/`_, _ =` (trừ Rollback); ~32 `_ = json.Unmarshal(...)` (vd. `dataio/dataio.go:200,211,324,481`, `auth/session.go:145`, `rbac/dynamic.go:88`). Đáng chú ý: `iam/users.go:492` `_ = s.auth().SendLink(... "auth.invitation" ...)` và `iam/batch.go:83` — gửi thư mời thất bại **không log, không metric**, trong khi `sendAlert` (`auth/login.go:145`) log đúng. `auth/login.go:754` `_ = s.Mailer.Send(... "auth.email_change_notice" ...)` cũng im lặng.
- Root cause: `Mailer.Send` chỉ xếp job vào hàng đợi (comment `login.go:140`) nên lỗi hiếm, vì vậy bị coi nhẹ; Unmarshal dữ liệu do chính hệ thống ghi nên coi là không thể lỗi.
- Impact: hiếm nhưng khi hàng đợi/DB lỗi thì admin tạo user và **không có mail, không dấu vết** (Likely, chưa tái hiện). Unmarshal lỗi → dữ liệu rỗng đi tiếp (vd. import row rỗng) thay vì báo hỏng dữ liệu.
- Recommendation: (a) dùng cùng helper log-on-error như `sendAlert` cho mọi `Mailer.Send` sau commit; (b) với `json.Unmarshal` từ DB: trả lỗi hoặc log Warn kèm id, riêng nơi fail-closed đã có chú thích thì giữ.
- Effort: S · Breaking change: No · Verification: test fake Mailer trả lỗi → có log; grep `_ = json.Unmarshal` còn lại đều có chú thích.

### [CODE-05] Mã ticket review gắn vào bình luận và tên file test
- Severity: Low · Priority: P2 · Confidence: Medium (đếm bằng regex, đã kiểm mẫu) · Status: Confirmed
- Evidence: ≈271 dòng chú thích dạng `(EXT M9 / EXT2 R2-S7)`, `review PSR3 #1`, `external review #7` (`storage/service.go:214-217`); tên file test như `ext2_k1_test.go`, `ext3_k5_test.go`, `n6_grantcap_test.go`, `o1_test.go`, `h1_test.go` — regex ước lượng ~200/288 test file mang mã đợt/ticket (có thể over-match).
- Root cause: quy trình "wave" của agent (docs/progress) ghi lịch sử vào code.
- Impact: người mới không hiểu "EXT M9" nếu tài liệu review bị xoá/di chuyển; tên test không nói hành vi được kiểm → khó tìm test khi sửa tính năng.
- Recommendation: dùng comment mô tả *invariant* (giữ lại lý do), đổi tên test theo hành vi khi chạm vào file (không đổi hàng loạt). Chạm vào `*_test.go` có `git mv` an toàn nhưng nhiễu lịch sử → làm cơ hội, P3-ish.
- Effort: M (dần dần) · Breaking change: No.

### [CODE-06] TS: `createApp()` 634 dòng; `as any` lặp quanh router
- Severity: Medium · Priority: P2 · Confidence: High · Status: Confirmed
- File: `web/packages/webkit-app/src/createApp.tsx:296` (929 dòng file, một hàm 634 dòng) · 11 `as any` ở `createApp.tsx:202,470,757`, `GlobalSearchModal.tsx:100`, `AppShell.tsx:386`, `LoginPage.tsx:66-73`, `MfaPage.tsx:44,61`, `EnrollMfaPage.tsx:80`.
- Evidence: `navigate({ to: returnTo as any })`, `search: { return_to: … } as any`.
- Root cause: router TanStack chưa gắn type route-tree ở package app (đường dẫn động từ `return_to`/slot plugin), nên cast ở từng điểm gọi.
- Impact: mất kiểm tra type đúng ở đường điều hướng đăng nhập (liên quan open-redirect: đã có `safeInternalPath`/`safePath.ts` giảm rủi ro, nhưng type không giúp). `createApp` khó đọc/test: dựng route tree, guard, provider, plugin slot một chỗ.
- Recommendation: (a) một helper `navigateToPath(navigate, path: SafePath)` chứa duy nhất một cast, đầu vào là kiểu brand `SafePath` do `safeInternalPath` trả; (b) tách `createApp` thành `buildRoutes()`, `buildProviders()`, `buildGuards()`.
- Effort: S (a) / M (b) · Breaking change: No (nội bộ) · Verification: `tsc` + Vitest + Playwright auth flow; `grep 'as any'` còn ≤ 1.

### [CODE-07] TS: component trang rất lớn, nhiều `useState`
- Severity: Low · Priority: P3 · Confidence: High · Status: Confirmed
- Evidence: `ReportsPage` 568 dòng, `AdminIamPage.UsersSection` 504, `BindingsSection` 403, `SecurityTab` (`PersonalSettingsPage.tsx:214`) 378, `SystemSettingsSection` 349; `BindingsSection.tsx` 7 `useState`. `DataTable.tsx` 1025 dòng, `PageTemplates.tsx` 928.
- Root cause: container component giữ cả state UI, query, mutation và JSX.
- Impact: khó tái sử dụng, re-render rộng, khó viết test component. Không có bằng chứng lỗi cụ thể → chỉ là nợ bảo trì.
- Recommendation: trích custom hook (`useBindingsQuery`, `useUserActions`) và sub-component khi sửa trang đó; không tách chủ động.
- Effort: M · Breaking change: No.

### [CODE-08] 31 `go` statement trần ngoài `Deps.Go`; lỗi `Run` bị bỏ
- Severity: Low · Priority: P3 · Confidence: Medium · Status: Likely
- Evidence: `webkit/app.go:269 go func() { defer workers.Done(); _ = a.plugins.Run(runCtx) }()`; `plugins/listen.go:89 _ = m.NewWatchdog(m.watchdog).Run(ctx)`. `Watchdog.Run` tự log Warn và chỉ trả `nil` nên hiện **vô hại**; `Manager.Run` trả lỗi từ `listenOnce`? (chưa đọc hết).
- Impact: nếu `Run` sau này trả lỗi thật, worker nền chết im lặng.
- Recommendation: log lỗi trả về (`if err := …; err != nil { log.Error }`) trong wrapper chung `a.goWorker(name, fn)`. Hạ tầng đã có `pluginlint` cấm `go` trần cho plugin — áp quy ước tương tự cho kernel.
- Effort: XS · Breaking change: No.

### [CODE-09] Magic number thời lượng rải rác (85 chỗ `N * time.Second/Minute/Hour`)
- Severity: Info · Priority: P3 · Confidence: Medium · Status: Confirmed
- Evidence: `plugins/plugins.go:110,128` (30s), `watchdog.go:31-46` (5s/10s/30s/5m), `sso/sso.go:238` `time.Now().Add(10 * time.Minute)` (TTL state SSO nhúng thẳng), `deps.go:104` timeout 10s. Phần lớn trong block default có tên field → chấp nhận được; `sso.go:238` là ví dụ nên đặt hằng.
- Recommendation: chỉ đặt hằng có tên cho TTL bảo mật (SSO state, reset token 30 phút ở `login.go:568`). Effort: XS.

### [CODE-10] `any`/`interface{}` nhiều nhưng chủ yếu ở biên JSON — không hành động
- Severity: Info · Confidence: Medium · Status: Confirmed
- Evidence: ~781 lần xuất hiện `any`/`interface{}` (gồm cả từ "any" trong comment); cao nhất `me/me.go` 36, `system/openapi.go` 31 (merge OpenAPI = `map[string]any` hợp lý), `sso/scim.go` 30 (SCIM payload), `pagination/list.go` 23. Là biên (de)serialize JSON động; không thấy `any` lan vào domain.
- Recommendation: không cần sửa; chỉ cân nhắc struct có kiểu cho `me.go` nếu schema ổn định.

## 4.1 Bảng xếp hạng nợ kỹ thuật (theo bằng chứng)

| # | Module / file | LOC | Hàm >100 dòng | Hàm dài nhất (cc proxy) | Dấu hiệu bổ sung | Ghi chú |
|---|---|---|---|---|---|---|
| 1 | `core/iam/users.go` | 1589 | 3 | `disableUserIn` 115 | 31 hàm, handler+nghiệp vụ lẫn | CODE-01 |
| 2 | `core/rbac/handlers.go` + `service.go` | 1108 + 1048 | 3 (`handleCreateBinding` 195, `handlePatchRole` 136, `SyncPermissions` 134) | cc≈51 | tên test theo ticket (10+ file `ext*_/ *_test`) | CODE-01/02/05 |
| 3 | `core/storage/service.go` | 891 | 1 (`Put` 200, cc≈47) | quota + lock + SQL inline | vùng nhạy cảm | CODE-02 |
| 4 | `core/sso/{sso,scim}.go` | 821 + 979 | 1 (`login` 177, cc≈59) | `scimPatchGroup` nesting 8 | 30× `any` | CODE-02 |
| 5 | `platform/batch/batch.go` | 778 | 1 (`run[P]` 183, nesting 6, cc≈55) | generic nhiều tham số | API công khai | CODE-02 |
| 6 | `core/audit/{audit,dynamic,plugin_pending}.go` | 1201+… | 3 (`Query` 191, `drainOnce` 158 nesting 7) | 49 hàm trong 1 file | | CODE-01/02 |
| 7 | `core/dataio/{dataio,http}.go` | 934 + 884 | 3 | 7× `_ = json.Unmarshal` | | CODE-04 |
| 8 | `webkit-app/createApp.tsx` | 929 | 1 (634 dòng TS) | — | 3× `as any` | CODE-06 |
| 9 | `platform/config/config.go` | 940 | 1 (`Validate` 198, cc≈108) | `os.Exit` ở `:341` | nợ thấp thực tế (if phẳng) | bỏ qua |
| 10 | `webkit-app/pages/reports/ReportsPage.tsx` & `AdminIamPage.tsx` | 601 / 929 | 2 (568 / 504) | — | state dày | CODE-07 |

## 4.2 Đề xuất refactor có phạm vi

| Việc | Ở đâu | Effort | Rủi ro |
|---|---|---|---|
| Gom `containsPattern`/`newID`/`filterHash` về helper nội bộ | `go/internal/core/{rbac,iam,search,sso}` | XS | Rất thấp |
| Log lỗi `Mailer.Send` sau commit qua helper chung | `iam/users.go:492`, `iam/batch.go:83`, `auth/login.go:754` | S | Thấp |
| Helper `navigateToPath` + brand `SafePath`, bỏ 11 `as any` | `webkit-app` | S | Thấp |
| Tách file `users.go` → http/invite/lifecycle (chỉ di chuyển) | `core/iam` | S–M | Thấp |
| Tách `nsStore.Put` thành các bước (sau khi bổ sung test quota) | `core/storage` | M | Trung bình (vùng quota/lock) |
| Tách `createApp` thành `buildRoutes/Providers/Guards` | `webkit-app` | M | Thấp–TB |

Không đề xuất đổi kiến trúc lớn; tất cả thay đổi nội bộ, không phá public API.

## 5. Điểm hạng mục: **7.0 / 10** (Confidence: Medium)

- **Đạt:** type-safety TS xuất sắc; xử lý lỗi/wrapping nhất quán; panic/global/context kỷ luật; comment giải thích "vì sao" (nhiều chỗ quá chi tiết nhưng hữu ích); ranh giới package và facade public rõ.
- **Trừ:** file/hàm quá lớn ở các module core then chốt (CODE-01/02, −1.0); trùng lặp helper bảo mật và nuốt lỗi mail (CODE-03/04, −0.5); `createApp` + `as any` (CODE-06, −0.5); comment/test gắn ticket (CODE-05, −0.5); chưa xác minh bằng linter/coverage (−0.5 do bất định).
- **Nâng điểm lên ~8:** tách `users.go`/`rbac/handlers.go`, gom helper trùng, bỏ `as any`, log lỗi mail, đạt `gocyclo`/`funlen` ngưỡng hợp lý trong CI (không gate hàng loạt: đặt baseline).

## 6. Chưa xác minh được

- Kết quả `golangci-lint`, `go vet`, `tsc --noEmit`, eslint thực tế; coverage theo package (CI gate 75% chỉ là tổng).
- Cyclomatic thật (gocyclo/gocognit) — số liệu ở đây là proxy.
- Closure lồng trong hàm (không đo độ dài riêng) và method trong `sql.go` sinh tự động (đã loại).
- Tác động thực của `_ = SendLink` (cần giả lập lỗi queue) — Likely, chưa tái hiện.
- Con số "~200/288 test file mang mã ticket" là regex ước lượng; đã kiểm mẫu ≥40 tên cụ thể nhưng không đếm tay toàn bộ.
- Phần TS dùng `web/apps/demo` và `webkit-testkit` chỉ quét bằng grep, chưa đọc sâu.

Scratch metric: `/tmp/claude-1000/s/543029975273/scratchpad/03-code/{funcs,cc}.txt`.
