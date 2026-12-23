# 03 — Code Quality (Agent 03-code, scope `origin/master` 2a0e09e)

## 1. Phạm vi & phương pháp

- Đọc code thật + đo bằng shell (read-only, không build/test). Danh sách file: `git ls-files` rồi loại `*_test.go`, `*.gen.go`, `*.sql.go` (sqlc), `store/models.go|db.go|querier.go`, `*.test|spec|stories|d.ts`.
  Kết quả: **247 file Go** (go/**, plugins/inventory/backend) và **176 file TS/TSX** (webkit-core/ui/app/testkit, apps/demo, plugins/inventory/frontend).
- Độ dài hàm Go: awk từ dòng `^func ` đến `^}` đầu tiên (đúng với code đã gofmt; hàm lồng closure tính vào hàm ngoài). 2498 hàm đo được.
  Độ sâu lồng: số tab đầu dòng lớn nhất mỗi file. Proxy cho cyclomatic complexity, **không** phải số đo CC thật.
- Swallow: grep `^\s*_ = ` và `_ = json.Unmarshal`. Số đếm là grep thô, có thể gồm cả `Close()` vô hại — đã lọc tay các trường hợp được trích.
- TS: grep `as any`, `as unknown as`, `eslint-disable`, `.catch(() => undefined)`, đếm hook mỗi file; độ dài component theo dòng khai báo.
- Đã đối chiếu `docs/DECISIONS.md` (mục "lỗi bị nuốt", "notifyutil") trước khi kết luận về best-effort.
- Giới hạn: không chạy `go vet`/`gocyclo`/`eslint`/`tsc`; không đọc hết 92k dòng — đọc sâu ~15 hàm/file đại diện.

## 2. Tóm tắt

- Chất lượng tổng thể **tốt**: 0 `TODO/FIXME`, 7 `panic` (đều ở init/programmer-error), 219/405 `fmt.Errorf` dùng `%w`, comment giải thích "vì sao" kèm mã tham chiếu (EXT3, SEC-26), quyết định swallow được ghi vào DECISIONS.
- Nợ kỹ thuật tập trung ở **một số "file/hàm khổng lồ"**: `iam/users.go` (1601 dòng), `audit/audit.go` (1211), `jobs/jobs.go` (1184), `config.go` (1131), `rbac/handlers.go` (1122); 37 hàm >100 dòng, 128 hàm >60 dòng. Phía TS: `DataTable` (~840 dòng trong một hàm), `createApp` (~650 dòng closure), `PersonalSettingsPage` (1087 dòng).
- **Lỗi bị nuốt không log** ở đường mail/audit/job: `_ = s.auth().SendLink(...)` ×6 (mời user, reset mật khẩu, MFA reset), audit sau export dữ liệu cá nhân bị `_ =`. Khác với `notifyutil.SendBestEffort` (có log) nên **không nhất quán**.
- ~20 chỗ `_ = json.Unmarshal` trên JSONB do chính hệ thống ghi; phần lớn chấp nhận được nhưng `dataio` (params import) và `auth/session` (pending) lặng lẽ về giá trị rỗng.
- TS: type safety khá (18 `any`, 13 `as unknown as`, 8 eslint-disable đều có lý do inline); `as any` tập trung ở `navigate({to: x as any})` (TanStack Router typed routes).
- Global mutable state ít và có kiểm soát (`sync.Map`, `OnceValue`, channel semaphore); hai `var` có thể bị test sửa (`verifyPageSize`, `retentionBatchSize`, `passwordSlotWait`).

## 3. Điểm mạnh

- Comment "why" kèm tham chiếu truy vết: `go/internal/core/auth/session.go:133` ("the user is locked, disabled or gone, possibly since the caller read it (EXTERNAL-7 #2)"), `dataio/restriction.go:37` (`// unreadable: withTokenRestriction fails closed`).
- Fail-closed + quyết định ghi chép: DECISIONS.md:627 ("A2.1 ... trả lỗi ... quyết định bảo mật nên fail closed").
- `notifyutil.SendBestEffort`: chạy trong savepoint + log `user_id, kind, err` (DECISIONS.md:12/630) — mẫu tốt cho best-effort.
- `httpx.Fail` + `apierr.*` thống nhất; validation gom `[]apierr.FieldError` rồi trả một lần (`rbac/handlers.go:635-651`).
- `PluginBoundary`/`ModulePage` bảo vệ lỗi plugin; mutation error đi qua sink toast chung (`createApp.tsx:264`) — vì vậy `.catch(() => undefined)` ở dialog xác nhận (GroupDetail, GroupMembersTab, UserMenu…) là **có chủ đích**, lỗi đã hiện toast.
- Panic chỉ ở chỗ không thể phục hồi: `validate.go:71` (sai kiểu tham số), `migrations/embed.go:16`, `module/services.go:80`; `db.go:187` re-panic sau rollback.
- Guard lint trong code: eslint-disable đều kèm `-- lý do` (vd `BulkRunDialog.tsx:139`).

## 4. Findings

### [CODE-01] Lỗi gửi mail liên kết (mời/reset/MFA reset) bị nuốt, không log
- Severity: Medium · Priority: P1 · Confidence: High · Status: Confirmed
- File: `go/internal/core/iam/users.go` · Lines: 492, 570, 870, 1366, 1420; `go/internal/core/iam/batch.go:83`; `go/internal/core/auth/login.go:754` · Component: iam / auth
- Evidence:
  ```go
  _ = s.auth().SendLink(r.Context(), in.Email, "auth.invitation", "/invite", tok)   // users.go:492
  _ = s.Mailer.Send(ctx, u.Email, "auth.email_change_notice", ...)                  // login.go:754
  ```
  Ngược lại `RequestPasswordReset` (login.go:573) `return s.SendLink(...)` — cùng thao tác, hai chính sách.
- Root cause: không có helper chung "best-effort + log"; mỗi chỗ tự `_ =`. DECISIONS chỉ biện minh best-effort cho `Notify.Send` (có log), không cho mail.
- Impact: SMTP lỗi → admin nhận 201/200, token đã tạo nhưng user không bao giờ nhận link; không có dấu vết log để vận hành truy ra. `noopMailer` (service.go:56) ít nhất log Warn, còn đường lỗi thật thì im lặng.
- Recommendation: helper `sendLinkBestEffort(ctx, log, to, tpl, ...)` log `template`, `err` (không log địa chỉ/token), hoặc đưa vào outbox có retry; thống nhất ghi vào DECISIONS.
- Effort: S · Breaking change: No · Verification: unit test với Mailer lỗi, assert log và response không đổi.

### [CODE-02] Audit ghi sau thao tác nhạy cảm bị nuốt (export dữ liệu cá nhân, export CSV, MFA factor)
- Severity: Medium · Priority: P1 · Confidence: High · Status: Confirmed
- File: `go/internal/core/privacy/privacy.go:723`, `dataio/dataio.go:653`, `me/me.go:619`, `auth/handlers.go:273` · Component: privacy/dataio/me/auth
- Evidence:
  ```go
  _ = m.svc.Tx.WithTx(ctx, func(tx pgx.Tx) error { return m.svc.Audit.InTx(ctx, tx, ...Action: "privacy.personal_data.export" ...
  _ = s.Do(r.Context(), func(tx pgx.Tx) error { ...Auditf(... "auth.mfa_factor_added" ...); return s.SecurityNotice(...) })
  ```
  Dữ liệu đã được ghi vào response (privacy.go:735) sau khi audit lỗi mà không biết.
- Root cause: audit chạy **sau** side-effect trong tx riêng, lỗi bị bỏ; trong khi các đường khác audit trong cùng tx với thay đổi (đúng mẫu).
- Impact: mất bản ghi audit (và `SecurityNotice` đi kèm ở me.go:619 bị nuốt chung với audit) cho hành động nhạy cảm; khó phát hiện. Lưu ý: cần xác nhận ADR về "audit ở export là best-effort" — không tìm thấy trong DECISIONS (Unverified về ý đồ).
- Recommendation: ghi audit **trước** khi stream (fail → trả lỗi) hoặc tối thiểu log Error; `me.go:619` đưa vào cùng tx với việc thêm factor.
- Effort: S–M · Breaking change: No (hành vi lỗi hiếm) · Verification: test chèn lỗi Audit, assert request fail hoặc log.

### [CODE-03] `_ = json.Unmarshal` trên JSONB về giá trị rỗng, vài chỗ đổi hành vi
- Severity: Low · Priority: P2 · Confidence: Medium · Status: Confirmed (số lượng), Likely (tác động)
- File: `dataio/dataio.go:200,211,324,356,481`; `dataio/http.go:429,430,510`; `auth/session.go:145,173`; `settings/settings.go:324,597,771`; `privacy.go:712`; `me/me.go:243` · Component: nhiều
- Evidence: `params := map[string]any{}; _ = json.Unmarshal(paramsRaw, &params)` (dataio.go:210-211) rồi commit chạy với `params` rỗng.
- Root cause: tin rằng JSONB do hệ thống ghi luôn hợp lệ; không có helper `mustDecodeStored` log khi lỗi.
- Impact: dữ liệu hỏng/đổi schema ⇒ import commit với params rỗng thay vì fail (dataio), `me` preferences quay về mặc định không báo. Các chỗ như `restriction.go:37` đã đúng (fail closed + comment).
- Recommendation: helper chung `decodeStored(raw, &v, log, what)` — trả lỗi ở dataio (nghiệp vụ), log Warn ở nơi chỉ hiển thị (notify/http.go:104).
- Effort: S · Breaking change: No · Verification: test với JSONB hỏng.

### [CODE-04] File/hàm Go quá lớn, nhiều trách nhiệm
- Severity: Medium · Priority: P2 · Confidence: High · Status: Confirmed
- Evidence (xem bảng §6): `iam/users.go` 1601 dòng/31 hàm (HTTP handler + validation + SQL + audit + mail); `storage.nsStore.Put` 208 dòng; `audit/dynamic.go Service.Query` 204; `rbac.handleCreateBinding` 195 (decode → authz → validate → anti-escalation → super-admin rules → tx → audit → notify); `sso.login` 177; `webkit/serve.go serve` 171; `idempotency.Middleware` 168; `batch.run` 183. `jobs.Service` có 35 field (struct đo bằng awk), `audit.go` import/fan-out cao (49 hàm).
- Root cause: handler tự làm toàn bộ pipeline thay vì tách lớp (decode+validate / policy / persist / side-effects); đây là hệ quả của phong cách "một Service chứa mọi thứ".
- Impact: khó review/test từng nhánh (cần DB — nhiều test phải integration), PR dễ xung đột; độ lồng tối đa vừa phải (≤8 tab, trừ `testkit.go:202` có 14 tab, khả năng là raw string/literal, chưa xác minh).
- Recommendation: tách theo hướng an toàn: (a) `validateBindingInput` thuần (không I/O) + (b) `bindingPolicy.check` + (c) handler mỏng. Bắt đầu từ `handleCreateBinding`, `handlePatchRole`, `handleCreateImport`; tách `users.go` thành `users_http.go / users_invite.go / users_disable.go` (pure move, không đổi logic).
- Alternative: chỉ đặt ngưỡng lint (funlen 120) và không cho tăng.
- Effort: M–L (từng bước S) · Breaking change: No (nội bộ `internal/`) · Verification: test hiện có (364 file) giữ nguyên xanh; thêm unit test cho hàm thuần mới.

### [CODE-05] Frontend: component khổng lồ và closure `createApp`
- Severity: Medium · Priority: P2 · Confidence: High · Status: Confirmed
- File: `webkit-ui/src/components/DataTable.tsx` (1074 dòng; `DataTable` khai báo dòng 235 đến cuối, 28 hook); `webkit-app/src/createApp.tsx` (951 dòng; `createApp` từ 296 chứa `RouteError`, `ModulePage`, `RuntimeThemeProvider`, `App`… khai báo lồng nhau, dòng 347–935); `PersonalSettingsPage.tsx` (1087; `SecurityTab` ~380 dòng 215–594); `ReportChart.tsx` 944; `PageTemplates.tsx` 928.
- Impact: component khai báo **bên trong** hàm `createApp` không test/storybook riêng được, mỗi lần gọi tạo định danh component mới (an toàn vì gọi một lần, nhưng là bẫy cho người sửa). `DataTable` trộn chọn dòng, layout persist, resize, density, keyboard.
- Recommendation: kéo `ModulePage`, `RuntimeThemeProvider`, `mergeBrand`, `safeLogoUrl` ra module cấp file (nhận dependency qua props/context); tách `DataTable` thành hook `useTableLayout`, `useRowSelection` + subcomponent; tách `SecurityTab` theo factor (TOTP/WebAuthn/recovery).
- Effort: M · Breaking change: No (export giữ nguyên) · Verification: Vitest + Storybook + e2e hiện có.

### [CODE-06] Type safety TS: `as any` cho điều hướng và `LazyComponentLoader<any>`
- Severity: Low · Priority: P3 · Confidence: High · Status: Confirmed
- Evidence: 18 `any`: `navigate({ to: returnTo as any })` (MfaPage.tsx:44,61; LoginPage.tsx:66-73; AppShell.tsx:402; GlobalSearchModal.tsx:100), `LazyComponentLoader<any>` (core/modules/types.ts:46,60,86; PluginBoundary.tsx:82).
- Root cause: route động (từ server/plugin) không nằm trong typed route tree của TanStack.
- Recommendation: một hàm `navigateDynamic(path: string)` bọc cast duy nhất (+ `safePath` validate sẵn có); thay `any` bằng `ComponentType<Record<string, unknown>>`/generic `P = object`.
- Effort: S · Breaking change: No cho điều hướng; `LazyComponentLoader<any>` là public type của `webkit-core` → nên đổi bằng default generic (non-breaking) · Verification: `tsc`, `grep 'as any'` giảm.

### [CODE-07] `.catch(() => undefined)` rải rác không phân biệt có chủ đích
- Severity: Info/Low · Priority: P3 · Confidence: Medium · Status: Likely
- Evidence: 12 chỗ (GroupDetail.tsx:269, UserMenu.tsx:57,71, AppShell.tsx:243, DataTable.tsx:365, AdminSystemPage.tsx:281…). Đa số mutation đã có toast qua `MutationErrorToasts`; các chỗ `setTheme/setLocale/setDensity/setSidebarCollapsed` (preference) có thể mất lỗi thật.
- Recommendation: helper `ignoreHandled(promise)` có comment/đặt tên để đọc code biết "đã toast ở global"; với preference thì log `console.debug` ở dev.
- Effort: XS · Breaking change: No.

### [CODE-08] Trùng lặp nhỏ và tham số hoá bằng biến global
- Severity: Low · Priority: P3 · Confidence: High · Status: Confirmed
- Evidence: `decodeJSON` hai bản y hệt (`rbac/pagination.go:19`, `iam/service.go:483`); `trunc` helper cục bộ; 43 literal `N * time.Minute/Hour` trong `go/internal/core` (vd `login.go:568` `30*time.Minute`); biến package-level thay đổi được `verifyPageSize` (audit.go:838), `retentionBatchSize` (jobs.go:829), `passwordSlotWait` (password.go:35), `minHeartbeatInterval` (jobs.go:563) — dùng để test chỉnh.
- Recommendation: đưa `decodeJSON` về `httpx`; gom TTL vào const đặt tên (`passwordResetTTL`); biến test-only chuyển sang field của struct/option để tránh data race khi `t.Parallel`.
- Effort: S · Breaking change: No.

### [CODE-09] Thiếu `go vet`/lint ngưỡng độ phức tạp (Unverified)
- Severity: Low · Priority: P2 · Confidence: Low · Status: Unverified
- Không chạy được `gocyclo/funlen/gocognit`; không thấy bằng chứng trong phạm vi tôi đọc rằng CI chặn tăng độ dài hàm. Cần agent DevOps xác nhận `.golangci.yml`.
- Recommendation: bật `funlen`/`gocognit` ở chế độ "chỉ chặn code mới" (`new-from-rev`).
- Effort: XS.

## 5. Bảng file/module nợ kỹ thuật cao nhất (xếp hạng)

| # | File | Dòng | Hàm >100 dòng / lớn nhất | Vấn đề chính |
|---|---|---|---|---|
| 1 | `go/internal/core/iam/users.go` | 1601 | `disableUserIn` 126, `insertInvitedUsersTx` 114 | 31 hàm, HTTP+SQL+mail; 5× `_ = SendLink` |
| 2 | `go/internal/core/rbac/handlers.go` | 1122 | `handleCreateBinding` 195, `handlePatchRole` 144 | pipeline handler dài; rules lồng |
| 3 | `go/internal/core/audit/audit.go` + `dynamic.go`/`plugin_pending.go` | 1211 | `Query` 204, `drainOnce` 158, `prepare` 120 | 49 hàm; `publishRecorded` nuốt lỗi |
| 4 | `go/internal/core/jobs/jobs.go` | 1184 | — (46 hàm) | `Service` 35 field; notify `_ =` |
| 5 | `go/platform/config/config.go` | 1131 | `Validate` 203, `populate` 115 | bảng kiểm dài (chấp nhận được, nhưng là data-driven candidate) |
| 6 | `go/internal/core/storage/service.go` | 940 | `nsStore.Put` 208 | hàm đơn dài nhất repo |
| 7 | `go/internal/core/dataio/{dataio,http}.go` | 934+884 | `CommitImport` 135, `handleCreateImport` 176, `handleCommitImport` 113 | 7+6 `_ =`, unmarshal bị nuốt |
| 8 | `go/internal/core/sso/{sso,scim}.go` | 821+979 | `login` 177; scim lồng 8 tab | |
| 9 | `web/.../ui/components/DataTable.tsx` | 1074 | `DataTable` ~840 | 28 hook, 1 component |
| 10 | `web/.../app/createApp.tsx` | 951 | `createApp` ~650 | component lồng, 5 `as any` |
| 11 | `web/.../settings/PersonalSettingsPage.tsx` | 1087 | `SecurityTab` ~380 | 6 tab trong 1 file |
| 12 | `web/.../reports/ReportChart.tsx`, `ReportsPage.tsx`, `PageTemplates.tsx`, `AdminIamPage.tsx` | 944/732/928/929 | — | ReportsPage 26 hook |
| 13 | `go/platform/{batch,idempotency,query}` | — | `run` 183, `Middleware` 168, `Parse` 186 | thư viện công khai nên khó đổi, cần test đặc tả trước |
| 14 | `go/internal/cmd/corebench/main.go` | 1092 | `runCmd` 200 | tool nội bộ, ưu tiên thấp |

(Ngoại trừ: `schema.zod.ts` 1843 dòng là file sinh; `*.sql.go` sqlc.) `plugins/inventory` sạch: file lớn nhất 388 dòng (`attachments.go`), frontend 339 dòng.

## 6. Đề xuất refactor có phạm vi

| Hạng mục | Where | Effort | Risk |
|---|---|---|---|
| R1 helper best-effort-log cho mail + audit sau-side-effect (CODE-01/02) | `iam/users.go`, `auth/login.go`, `privacy.go`, `dataio.go`, `me.go` | S | Thấp |
| R2 helper `decodeStored` (CODE-03) | dataio, session, settings, me | S | Thấp (dataio đổi từ lặng lẽ sang lỗi — cần test) |
| R3 pure move: chia `users.go` thành 3–4 file | iam | S | Rất thấp |
| R4 rút `handleCreateBinding`/`handlePatchRole` thành validate + policy + persist | rbac | M | Trung bình (security-sensitive, giữ test IAM-09/EXT3) |
| R5 kéo component lồng khỏi `createApp`; tách `DataTable` thành hook | web-app, web-ui | M | Trung bình (hành vi render/memo) |
| R6 `navigateDynamic` + bỏ `any` ở loader | web-core/app | S | Thấp |
| R7 đưa `decodeJSON`, TTL const, biến test-only sang option | core/* | S | Thấp |
| R8 bật funlen/gocognit chỉ cho code mới | CI | XS | Thấp |

Không đề xuất thay đổi kiến trúc lớn.

## 7. Đề xuất điểm hạng mục: **7.5/10**

- Đạt: nhất quán lỗi (`apierr`/`httpx.Fail`), comment "why", ít panic/global, 0 TODO, test dày, quyết định swallow có ghi chép, `any` thấp so với 43k dòng TS.
- Trừ: file/hàm quá lớn (37 hàm >100 dòng, 8 file >900 dòng), swallow không log ở mail/audit/JSON (CODE-01..03) và không nhất quán với mẫu `notifyutil`, component FE lồng/khổng lồ.
- Confidence: Medium (không có số đo cyclomatic thật, không chạy linter).
- Nâng lên 8.5 nếu: R1+R2 hoàn tất, ngưỡng funlen chặn code mới, `users.go`/`handleCreateBinding`/`DataTable` được tách.

## 8. Chưa xác minh

- Cyclomatic/cognitive complexity thật (cần `gocyclo`, `eslint complexity`).
- Có bật `errcheck` hay không (nhiều `_ =` cho thấy có thể đã exclude) — cần xem `.golangci.yml`.
- Ý đồ của audit best-effort ở export (CODE-02): không thấy trong DECISIONS.
- `testkit.go:202` độ lồng 14 tab (chưa mở xem).
- Phần `web/packages/webkit-testkit` và `apps/demo` chỉ quét bằng grep, không đọc sâu.
