# 07 — Testing / QA Audit

Agent: 07-qa · Tiền tố finding: TEST · Ngày: 2026-12-23 · Snapshot: `master` @ `f349a55` (local)

## 1. Phạm vi & phương pháp

**Đã chạy (số liệu thật, log trong scratchpad `07-qa/`):**

| Lệnh | Kết quả |
|---|---|
| `go test -count=1 ./...` (Docker `golang:1.26`, không DB/Redis) | exit 0. 54 package `ok`, 0 FAIL, 27 `no test files` (trong đó có package Go lọt từ `web/node_modules`) |
| `go test -count=1 -json` trên `./go/... ./cmd/... ./examples/... ./plugins/...` | 415 test/subtest pass, **389 skip**, 0 fail (≈48% skip) |
| `cd web && npx vitest run` | **exit 1: 11 failed / 468 passed (479), 6 failed / 57 passed (63 file)**, 44s |
| Chạy lại 3 file lỗi riêng lẻ | vẫn 6 fail / 24 pass → lỗi tái hiện được, không phải do tải |
| `node --test tools/webkit-plugin/test/*.test.mjs` | 98/98 pass |
| `node --test api/spectral/rules.test.mjs` | 11/11 pass |

**Không chạy (giới hạn môi trường):** Playwright e2e (cần server/browser), test cần Postgres/Redis/Mailpit/S3 (cấm dùng dev DB), `-race`, coverage Go, Schemathesis, `go test` của `tools/webkit-plugin/analyzer`, `tools/create-webkit-app/test.mjs`, promtool. Vì vậy **không có con số coverage thật** trong báo cáo này.

**Đã đọc:** `.github/workflows/ci.yml`, `tools/go-coverage.py`, `Makefile`, `web/vitest.config.ts`, cấu hình Playwright, mẫu test auth (`flow_test.go`), testkit (`rolematrix_n5_test.go`), shutdown (`t2_shutdown_test.go`), grep `time.Sleep`/`t.Skip`/`Fuzz`/`Benchmark`.

**Lưu ý snapshot:** `git rev-list` cho thấy `master` cục bộ **thiếu 241 commit** so với `origin/master` (HEAD `f349a55` là tổ tiên của `origin/master` `2a0e09e`, 2026-12-23). Kết quả vitest bên dưới là của snapshot cũ; ở `origin/master` các file `HomePage.tsx`, `base1.screens.test.tsx`, `app.test.tsx` đã khác (`git diff --stat`). CI gần đây trên origin đều `success`. Chưa xác minh được việc các lỗi đã được sửa upstream.

## 2. Tóm tắt

- Go: 54/54 package có test pass ở chế độ không DB, nhưng gần một nửa test (389/804) tự skip; phần giá trị cao (auth/iam/rbac/sso/audit/jobs) chỉ thực sự chạy trong CI có Postgres/Redis.
- Frontend: vitest tại snapshot này **đỏ** (11 test, 6 file) — chủ yếu các test "Trang chủ"/home-widget-slot lỗi thời sau khi Home chuyển sang dashboard reports.
- Chất lượng assertion của test lõi bảo mật rất tốt: kiểm tra enumeration, Argon2 cost, throttle, replay MFA, ma trận role x endpoint, shutdown thật.
- CI là cổng chính và thiết kế đúng: `-race`, `-p 1`, coverage 75% trên mã viết tay (loại sinh tự động), Schemathesis, oasdiff, Playwright + axe, e2e-real không mock.
- Điểm yếu cấu trúc: không có frontend coverage, không có Go fuzz test, không có `t.Parallel()`, 45 `time.Sleep` trong test, DB dùng chung và `DROP SCHEMA core CASCADE`.
- Playwright demo e2e: `trace: 'off'`, không upload artifact khi fail ở job `test-contract`.

## 3. Điểm mạnh

1. **Assertion có sức phát hiện regression cao.** `go/internal/core/auth/flow_test.go:151` bảng 6 case đăng nhập, mỗi case một IP riêng để tránh throttle; khẳng định `invalid_credentials` giống nhau cho unknown/locked-wrong-pw (chống enumeration), và kiểm tra session id thô không được lưu (`stored != 0`).
2. **Test thuộc tính phi chức năng:** `TestAUTH05` đo chi phí Argon2 cho tài khoản không tồn tại (lấy min của 4 lần để chống nhiễu CI).
3. **Ma trận quyền toàn route:** `go/testkit/rolematrix_n5_test.go:27` gọi mọi route `/api/v1` bằng 4 principal; danh sách `matrixKnown` stale cũng làm test fail — chống "bỏ qua êm".
4. **Clock được inject** (`module.ClockFunc`, `flow_test.go:~85`) cho test session timeout/TOTP thay vì sleep.
5. **Test vòng đời thật:** `go/webkit/t2_shutdown_test.go` xác nhận `/readyz` 503 trong lúc drain, request vẫn được phục vụ, stream bị cắt, `Close` không treo.
6. **Cổng hợp đồng nhiều lớp:** oasdiff, Spectral (11 test), Schemathesis (`contract-fuzz`), `go/testkit/contract`, `apisurface` chặn bề mặt public API.
7. **Tooling test mạnh:** 98 test cho `webkit-plugin` (kể cả bypass ESLint/analyzer).
8. **Quy trình kỷ luật:** `retries: 0` ở cả hai cấu hình Playwright (không che flake); `trace: 'retain-on-failure'` ở e2e-real; `tools/go-coverage.py` tránh số coverage giả (ghi rõ lý do trong docstring).

## 4. Findings

### [TEST-01] Vitest đỏ tại snapshot HEAD — 11 test, 6 file
- Severity: High · Priority: P0 · Confidence: High · Status: Confirmed (tại `f349a55`); Likely đã sửa upstream (Unverified)
- File: `web/packages/webkit-app/src/base1.screens.test.tsx` (`:190,:199,:206`), `app.test.tsx` (`:90,:186`), `p4.plugins.test.tsx` (`:159,:199`), `p6.plugins.test.tsx` (`:207,:218`), `tests/a11y.test.tsx` (`:60`), `apps/demo/src/p5.evil.test.tsx` · Component: webkit-app Home
- Evidence: `Test Files 6 failed | 57 passed (63) · Tests 11 failed | 468 passed (479)`; `Unable to find an element by: [data-testid="home-widget-slot"]`; `Unable to find an element with the text: Thông báo chưa đọc`. `HomePage.tsx` ở HEAD chỉ còn `lazy(() => import('./reports/ReportsHome'))` (commit `06d4d05` "move reports into core") nên test cũ nhắm vào Home cũ không còn khớp. Một số lỗi còn in `Error: Not implemented: HTMLCanvasElement.prototype.getContext` (jsdom thiếu canvas cho widget chart).
- Root cause: commit đổi Home không cập nhật test/mocks; không có gate chạy vitest trước khi commit cục bộ (CI chặn ở PR nhưng HEAD cục bộ đã lệch origin).
- Impact: suite frontend không thể dùng làm tín hiệu tại snapshot này; lỗi che khuất regression thật của Home/slot plugin.
- Recommendation: đồng bộ với `origin/master`; nếu còn đỏ, cập nhật test theo `ReportsHome`, stub `HTMLCanvasElement.getContext` trong `vitest.setup.ts`.
- Effort: S · Breaking change: No
- Verification: `cd web && npx vitest run` exit 0 trên nhánh sau khi pull.

### [TEST-02] 48% test Go tự skip khi không có hạ tầng; biến môi trường không nhất quán
- Severity: Medium · Priority: P1 · Confidence: High · Status: Confirmed
- File: `Makefile:2,:6`; `go/internal/core/auth/flow_test.go:71`; `go/testkit/testkit.go:108` · Component: test infra
- Evidence: 389 skip / 415 pass; skip nhiều nhất ở `core/iam` 50, `webkit` 47, `core/auth` 40, `core/sso` 37. Thống kê biến: `WEBKIT_TEST_DB` (93 chỗ) nhưng `WEBKIT_TEST_DB_URL` (7 chỗ, kể cả `flow_test.go`). `Makefile:2` chỉ forward `-e WEBKIT_TEST_DB -e WEBKIT_TEST_REDIS`; CI đặt cả hai (`ci.yml:~206`).
- Root cause: hai tên biến cho cùng một DB; `make test` không có target DB.
- Impact: dev chạy `make test` với DB vẫn bỏ qua toàn bộ `TestAUTH*` (flow_test) mà không báo; "xanh cục bộ" không đại diện.
- Recommendation: gộp một biến (giữ alias), forward trong Makefile, thêm `make test-integration` dựng DB tạm; in tổng số skip cuối CI và fail nếu skip > ngưỡng khi `WEBKIT_TEST_DB` đã đặt.
- Effort: S · Breaking change: No
- Verification: chạy với DB tạm, số skip còn lại chỉ là các skip có chủ đích (superuser, Mailpit).

### [TEST-03] Test dùng chung một DB, `DROP SCHEMA core CASCADE`, buộc serial (`-p 1`), không `t.Parallel()`
- Severity: Medium · Priority: P2 · Confidence: High · Status: Confirmed
- File: `go/internal/core/auth/flow_test.go:72-77`; `go/testkit/rolematrix_n5_test.go:~40` · Component: test infra
- Evidence: `DROP SCHEMA IF EXISTS core CASCADE` trong `newFixture` và `t.Cleanup`; comment "other packages publish notices into the shared test DB… TRUNCATE core.privacy_notices"; `grep t.Parallel` = 0 file; CI `go test -p 1`.
- Root cause: một schema `core` toàn cục cho mọi package.
- Impact: (a) thời gian CI tăng tuyến tính; (b) nếu ai đó trỏ `WEBKIT_TEST_DB_URL` vào DB dev, schema `core` bị xoá (không có guard tên DB); (c) test phụ thuộc thứ tự/dọn của package khác.
- Recommendation: guard bắt buộc DB tên có hậu tố `_test`/biến `WEBKIT_TEST_ALLOW_DROP=1`; về dài hạn dùng database/schema riêng theo package (template database). Alternative: giữ `-p 1` và chỉ thêm guard (chi phí thấp).
- Effort: S (guard) / L (cô lập)
- Breaking change: No
- Verification: chạy hai package song song với `-p 4` không xung đột; guard từ chối DB không phải test.

### [TEST-04] Flakiness tiềm ẩn: 45 `time.Sleep` và test dựa trên đo thời gian
- Severity: Medium · Priority: P2 · Confidence: Medium · Status: Likely
- File: `go/internal/core/jobs/ext_k2_test.go:90` (2.5s), `go/internal/platform/pluginiso/q2_guards_test.go:106` (2.5s), `go/webkit/t2_shutdown_test.go:83` (200ms), `go/internal/core/auth/flow_test.go:179` (`TestAUTH05` tỉ lệ 0.5–2) · Component: Go tests
- Evidence: 45 lần `time.Sleep` trong 25 file test; một số đã dùng vòng polling có deadline (`jobs/t2_test.go:334`) — mẫu tốt; nhiều chỗ khác sleep cố định chờ goroutine (`jobs/p1_test.go:55`, `pluginiso/p7b_test.go:195`).
- Root cause: chờ theo đồng hồ thay vì điều kiện; thời gian Argon2 phụ thuộc tải máy.
- Impact: nguy cơ flake trên runner chậm, đặc biệt `-race -coverpkg`; hiện CI xanh nên mức độ thực chưa đo được (Unverified). Chưa có pipeline đo flake rate.
- Recommendation: thay bằng helper `eventually(cond, timeout)` (đã có mẫu ở `t2_test.go:334`); đặt `ratio` của TestAUTH05 dựa trên số lần Argon2 gọi (counter/hook) thay vì thời gian.
- Effort: M · Breaking change: No
- Verification: `go test -race -count=20` cho các package trên, không fail.

### [TEST-05] Không có coverage frontend, không có Go fuzz test
- Severity: Medium · Priority: P2 · Confidence: High · Status: Confirmed
- File: `web/vitest.config.ts` (không có khối `coverage`), `web/package.json` · Component: tooling
- Evidence: config chỉ có `environment/include/setupFiles`; `grep "func Fuzz"` = 0; benchmark chỉ trong 2 file.
- Root cause: coverage chỉ được áp cho Go (`go-coverage.py`).
- Impact: 63 file test frontend nhưng không biết phần nào của `webkit-app` (37 file test) / `webkit-ui` (10) thực sự được phủ; bộ parser lọc/phân trang/csv nhận dữ liệu tuỳ ý chưa được fuzz.
- Recommendation: bật `@vitest/coverage-v8` với ngưỡng thấp ban đầu (đo trước, không áp ngưỡng giả); thêm `FuzzParseFilter`/`FuzzKeyset`/`FuzzCSV` ở `go/platform/query`, `pagination`, `internal/platform/csvlist`. Thêm dependency cần PR riêng.
- Effort: S–M · Breaking change: No
- Verification: báo cáo coverage trong CI; fuzz chạy 30s trong nightly.

### [TEST-06] E2E demo không để lại artifact khi fail; phạm vi e2e hẹp
- Severity: Medium · Priority: P2 · Confidence: High · Status: Confirmed
- File: `web/e2e/playwright.config.ts` (`trace: 'off'`, reporter `list`), `.github/workflows/ci.yml:~345-350` · Component: CI e2e
- Evidence: job `test-contract` chạy `npx playwright test` không có bước `upload-artifact` (artifact chỉ ở e2e-real, `ci.yml:407`). 7 spec mock + 1 spec real-stack. `waitForTimeout(300)` ở `t3-csp.spec.ts:61` và vòng `waitForTimeout(1_000)` chờ bước TOTP ở `real/app.spec.ts:218,226`.
- Impact: lỗi e2e chỉ debug được bằng chạy lại; journey thật (đăng nhập + MFA, tạo user, đổi quyền, export) chỉ có 1 spec chạy trên stack thật.
- Recommendation: `trace: 'retain-on-failure'`, `screenshot: 'only-on-failure'`, upload `test-results/` khi `failure()`; thay `waitForTimeout(300)` bằng expect trên trạng thái cuối; chờ TOTP bằng `page.clock` hoặc tạo mã step tiếp theo thay vì ngủ tới 30s.
- Effort: S · Breaking change: No
- Verification: fail cố ý ở nhánh thử, artifact có trace.

### [TEST-07] Mô-đun mỏng test
- Severity: Low · Priority: P2 · Confidence: Medium · Status: Likely
- File: `go/internal/core/mcp` (1 file test), `go/internal/core/reports` (1 file), `web/packages/webkit-testkit` (0 test), `plugins/inventory/frontend` (ngoài `include` của vitest)
- Evidence: liệt kê file; `vitest.config.ts` include không có `plugins/**`. `mcp` là bề mặt AI-agent có quyền; `reports` vừa được chuyển vào core.
- Impact: bề mặt mới/ít kiểm thử nhất lại thay đổi nhiều nhất (git log gần đây). Plugin tạm dừng nên P2.
- Recommendation: xem mục 6 (test còn thiếu). Effort: M.

### [TEST-08] `Makefile test` không có `-race`/coverage; CI test-go không đặt `timeout-minutes`
- Severity: Low · Priority: P3 · Confidence: High · Status: Confirmed
- File: `Makefile:6`, `.github/workflows/ci.yml:168`
- Evidence: `test: ; $(DOCKER_GO) go test ./...`; chỉ job perf (`:616`) có `timeout-minutes`.
- Impact: lỗi race chỉ phát hiện ở CI; job treo chiếm tới 360 phút mặc định.
- Recommendation: thêm `test-race`, `timeout-minutes: 30`. Effort: XS.

### [TEST-09] Helper test `setupDB` chạy trước kiểm tra skip
- Severity: Info · Priority: P3 · Confidence: Medium · Status: Likely
- File: `go/internal/core/rbac/matrix_test.go:22-24` — `env := setupDB(t)` rồi mới `if os.Getenv("WEBKIT_TEST_DB") == "" { t.Skip() }` (skip không lý do). Nên skip trước và nêu thông điệp.
- Effort: XS.

## 5. Đề xuất điểm hạng mục: **7.0 / 10**

- **Lý do đạt:** chiều sâu và chất lượng assertion ở lõi bảo mật; test hợp đồng nhiều lớp; ma trận RBAC toàn route; test shutdown/lifecycle; CI nghiêm (race, coverage gate trên mã viết tay, retries 0); tooling có test.
- **Lý do trừ:** vitest đỏ tại snapshot (TEST-01); gần một nửa test Go phụ thuộc hạ tầng và `make test` cục bộ bỏ qua âm thầm (TEST-02); không có frontend coverage/fuzz; cô lập DB yếu và `DROP SCHEMA` không guard; e2e mỏng và thiếu artifact; 45 sleep.
- **Confidence:** Medium (không đo được coverage, không chạy test tích hợp/e2e/race).
- **Điều kiện nâng điểm lên 8.5+:** vitest xanh, một biến env duy nhất + guard DB, coverage frontend được đo, e2e có trace artifact, số liệu flake-rate từ CI.

## 6. Test còn thiếu (ưu tiên)

| # | Gì | Ở đâu | Vì sao |
|---|---|---|---|
| 1 | Test nâng cấp migration: áp dụng migration phiên bản trước lên DB có dữ liệu mẫu, rồi chạy bản mới | `go/internal/migrations` (hiện chủ yếu guard test) | 46 migration, thay đổi phá vỡ trong [Unreleased]; rủi ro mất dữ liệu khi nâng cấp |
| 2 | `ReportsHome` + datasets: render, trạng thái lỗi "—", quyền, tải lười; dùng stub canvas | `web/packages/webkit-app/src/pages/reports` | thay thế test Home lỗi thời; mô-đun vừa chuyển vào core |
| 3 | Fuzz `query` filter parser, `pagination` keyset cursor, `csvlist` | `go/platform/query`, `pagination`, `internal/platform/csvlist` | đầu vào không tin cậy từ HTTP |
| 4 | MCP: từ chối công cụ khi thiếu quyền, giới hạn kích thước, prompt-injection qua nội dung dữ liệu | `go/internal/core/mcp` (1 file test) | bề mặt agent có đặc quyền, test mỏng |
| 5 | Đồng thời: hai request cùng `Idempotency-Key`; hai `If-Match` song song lên cùng user; thu hồi session đồng thời với request đang chạy | `go/platform/idempotency`, `core/iam`, `core/auth` (chạy với `-race`) | TOCTOU/cạnh tranh ghi; hiện chỉ có `-race` chung, ít test cạnh tranh có chủ đích (10 file dùng WaitGroup/errgroup) |
| 6 | Crash/khởi động lại giữa chừng của jobs/outbox: worker chết giữa lúc xử lý, job được nhận lại đúng một lần | `go/internal/core/jobs` | độ bền của outbox |
| 7 | e2e thật: login + MFA → tạo user → gán role scope → user đó bị 403 trên route khác | `web/e2e/real` | hiện chỉ 1 spec real-stack |
| 8 | Test tương thích: client OpenAPI cũ vs server mới ngoài oasdiff (ví dụ thêm enum, đổi mã lỗi) | `go/testkit/contract` | bảo đảm COMPATIBILITY.md |
| 9 | Axe cho các trang admin còn lại (audit, reports) và test bàn phím cho DataTable | `web/e2e/specs`, `tests/a11y.test.tsx` | a11y chỉ phủ một phần trang |
| 10 | Test chịu lỗi Redis/Postgres mất kết nối giữa chừng (degrade, readyz) | `go/webkit/redis_test.go`, `ops` | Redis bắt buộc từ [Unreleased] |

## 7. Chưa xác minh được

- Coverage Go thực tế và 75% gate (cần `-coverpkg` với DB; không chạy).
- Kết quả 389 test bị skip (có thể đỏ ở CI, nhưng CI gần đây xanh trên origin).
- Flake rate thật, thời gian CI, độ ổn định của `-race`.
- Playwright (demo + real), Schemathesis, promtool, `create-webkit-app/test.mjs`, analyzer Go.
- Việc 11 lỗi vitest đã được sửa ở `origin/master` hay chưa.
