# 07 — Testing / QA (agent 07-qa, prefix TEST)

Phạm vi: `origin/master` = `2a0e09e` (checkout HEAD trùng). Ngày chạy: 2026-12-23.

## 1. Phạm vi & phương pháp

**Đã chạy (số thật, log trong `/tmp/claude-1000/s/543029975273/scratchpad/07-qa/`):**

| Suite | Lệnh | Kết quả |
|---|---|---|
| Go (không DB/Redis) | `docker golang:1.26 go test -count=1 -json ./...` | 86 package: **59 ok, 0 FAIL, 27 "no test files"**. Test: **572 pass, 0 fail, 452 skip** (skip = thiếu `WEBKIT_TEST_DB`/`_DB_URL`/`_REDIS`). Không có race (`-race` không chạy). |
| Frontend | `cd web && npx vitest run` | **73 file pass / 73; 544 test pass / 544**; 36.8s. Cảnh báo jsdom "Not implemented: HTMLCanvasElement.getContext" (7 lần, vô hại). |
| webkit-plugin CLI | `node --test tools/webkit-plugin/test/*.test.mjs` | tests 143: **142 pass, 1 fail**. File fail: `context.test.mjs` — `ERR_MODULE_NOT_FOUND: Cannot find package '@modelcontextprotocol/sdk'`. Nguyên nhân là môi trường: CI chạy `npm ci --prefix tools/webkit-plugin --ignore-scripts` trước (`ci.yml:347`), tôi bị cấm `npm ci`. **Không phải lỗi code.** |
| Spectral rules | `node --test api/spectral/rules.test.mjs` | 11/11 pass |
| create-webkit-app | không chạy | `tools/create-webkit-app/test.mjs` gọi `npx --yes @stoplight/spectral-cli`, `go mod tidy`, `npm install` → cần mạng (`test.mjs:131,157,170`). |

**Không chạy (theo brief):** Playwright, test cần DB/Redis (452 test Go bị skip), `-race`, k6, analyzer Go module riêng của `tools/webkit-plugin/analyzer`, `plugins/_dxfix/backend`.
Hệ quả: pass 100% ở đây **không chứng minh** phần lớn logic nghiệp vụ lõi (auth/rbac/iam/jobs/privacy… đều là integration cần Postgres); bằng chứng đó chỉ có ở CI.

**Đã đọc:** `.github/workflows/ci.yml`, `Makefile`, `tools/go-coverage.py`, `web/vitest.config.ts`, `go/testkit/contract/contract.go`, mẫu test auth (`flow_test.go`, `t1_external7_test.go`), rbac (`matrix_test.go`), grep toàn repo cho sleep/skip/DROP/env. Dùng `gh run list`/`gh api` (chỉ đọc) để xem lịch sử CI và branch protection.

Ghi chú quy trình: một lệnh grep của tôi vô tình in ra vài dòng từ `docs/audit/archive/` (do grep `-rn` trên `docs`). Tôi không dựa vào nội dung đó; mọi kết luận dưới đây tự xác minh từ source.

## 2. Tóm tắt

- Chiến lược nhiều lớp và đầy đủ về mặt thiết kế: unit + integration Postgres/Redis thật, runtime contract validation (kin-openapi) trong test, oasdiff, Schemathesis (dry-run + fuzz trên app sống), Playwright mock + "real", axe/storybook a11y, promtool, perf smoke, rolling-upgrade, DAST, gate coverage Go 75%.
- Phần chạy được không cần hạ tầng đều xanh (Go 572/0, vitest 544/0, spectral 11/11, plugin CLI 142/143 với 1 lỗi môi trường).
- **Rủi ro lớn nhất không nằm ở test mà ở cách enforce:** `master` **không có branch protection** (API trả 404), CI chạy sau push; 3/15 run gần nhất trên master là `failure`, 6 `cancelled`. Required checks không được ép.
- Cách ly test DB yếu: 1 DB dùng chung + `DROP SCHEMA core CASCADE` không guard trong 3 package; hai tên biến môi trường; Makefile chỉ forward 2 trong 3 biến → `make test` âm thầm skip auth/sso/me.
- 452/1024 test Go (~44%) skip khi chạy cục bộ không DB → vòng phản hồi dev kém, và không có cảnh báo rõ khi "xanh nhưng skip".
- Frontend không có cấu hình coverage/threshold nào; Go có gate nhưng con số thực tế không được xác minh ở đây.
- Chất lượng assertion mẫu tốt (giá trị chính xác, clock inject, poll có deadline), nhưng 55% file test đặt tên theo mã vòng review (`t1_external7`, `p7b`, `ext_k2`) → khó đọc/tra cứu.
- Có ~45 `time.Sleep` trong test Go (28 file) — phần lớn là poll ngắn, nhưng một số là sleep mù 0.5–2.5s.
- Không có fuzz test Go (`func Fuzz` = 0), không có goleak, không `t.Parallel()` (0) — hợp lý với DB dùng chung nhưng làm suite tuần tự.

## 3. Điểm mạnh

- **Runtime contract test**: `go/testkit/contract/contract.go:1-8` — mọi request/response của test khớp operation OpenAPI bị kiểm bằng kin-openapi; response luôn được kiểm kể cả problem+json. Bắt drift spec↔code ngay trong test thường.
- **Nhiều lớp contract trong CI**: `api-breaking` (oasdiff, `ci.yml:117`), `core-api-compat` (`:137`), Schemathesis ghim `4.4.1` (`:463`, job `contract-fuzz :746` blocking), Spectral có test riêng (11 test).
- **Gate coverage đúng cách**: `tools/go-coverage.py` loại code sinh/cmd/testkit, gộp `-coverpkg=./...`, fail dưới 75% (`ci.yml:246-247`). Chạy `-race -p 1`.
- **Assertion cụ thể, đường lỗi/đồng thời được test**: `TestT_1_ParallelPasswordGuesses` khẳng định chính xác `invalid_credentials == 3`, `rate_limited == 12`, rồi kiểm throttle được xóa (`auth/t1_external7_test.go:~180-200`); `TestRBAC03_CoreRoleMatrix` so khớp ma trận role→permission đúng chuỗi, kể cả khi module "thù địch" đăng ký sai DefaultRoles (`rbac/matrix_test.go:17-80`). Clock inject (`s.Clock = module.ClockFunc`) thay vì sleep cho logic thời gian (`auth/flow_test.go:~97`).
- **Poll có deadline** thay vì sleep cố định ở nhiều chỗ (`t1_external7_test.go:~156-165`, `jobs/t2_test.go:334`).
- Bề mặt API công khai bị chặn bằng allowlist test (`go/internal/apisurface`), lifecycle/migration (`t2_migrate_test.go`, `t2_shutdown_test.go`), plugin isolation (`pluginiso/*`), `plugins/_evil`, `_e2edep`, `_dxfix` làm fixture cố ý.
- `tools/webkit-plugin`: 143 test nhanh (~17s) kiểm bypass SQL/ESLint, CODEOWNERS, isolation.
- Action trong CI ghim SHA; Playwright "real" upload trace (`ci.yml:543`).

## 4. Findings

### [TEST-01] master không có branch protection — required checks không được ép
- Severity: High
- Priority: P0
- Confidence: High
- Status: Confirmed
- File: GitHub repo settings (ngoài repo) · `.github/workflows/ci.yml:3-8` · Component: CI/release gate
- Evidence: `gh api repos/hieunyit/webkit/branches/master/protection` → `{"message":"Branch not protected","status":404}`. `ci.yml` trigger `push: branches [main, master]` + `pull_request`. `git log --first-parent --no-merges --since=2026-12-14` = 32 commit đi thẳng vào master (trên 111 first-parent), gồm 3 commit `feat/fix` ngày 12-21 (`c4076cc`, `6731ddc`, `6043815`: human-tx authorization, storage sealing — vùng bảo mật). `gh run list --branch master --limit 15`: 6 success, **3 failure** (`a0d6cb5`, `81e3fbd`, `d9ae689`), 6 cancelled.
- Root cause: CI là phát hiện sau push, không phải cổng trước merge. `concurrency.cancel-in-progress: true` (`ci.yml:14-16`) còn hủy run của commit trước khi push dồn.
- Impact: Một commit đỏ hoặc chưa qua CI có thể nằm trên master/được build image (`build-image` chỉ chạy khi các job `needs` xanh, nhưng việc merge thì không bị chặn). Với `cancel-in-progress` trên master, commit trung gian có thể không bao giờ có kết quả CI.
- Recommendation: Bật branch protection/ruleset cho `master`: required status checks (lint, test-go, test-web, test-contract, contract-fuzz, plugins, e2e-real), yêu cầu PR, cấm force-push; đặt `cancel-in-progress` chỉ cho `pull_request`, không cho `push` lên master.
- Alternative: Nếu repo private không đủ plan cho protection, dùng một job "gate" tổng hợp + quy ước merge qua PR và kiểm tra bằng script định kỳ.
- Effort: XS
- Breaking change: No
- Verification: `gh api .../branches/master/protection` trả 200 với `required_status_checks`; thử push trực tiếp bị từ chối. Lưu ý: memory của dự án nói "verified = PR green" và hiện tại có 32 commit direct — cần xác nhận với chủ repo rằng đây có chủ đích.

### [TEST-02] Cách ly DB test yếu: 1 DB dùng chung, `DROP SCHEMA core CASCADE` không guard, hai tên biến env, Makefile forward thiếu
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `go/internal/core/auth/flow_test.go:79,82`; `go/internal/core/sso/sso_test.go:364-365`; `go/internal/core/me/me_test.go:57-58`; `Makefile:2,6` · Component: test infra
- Evidence: `DROP SCHEMA IF EXISTS core CASCADE` thực thi vô điều kiện trên URL do env cung cấp. Grep `WEBKIT_TEST_ALLOW_DROP` trong `go/ plugins/ tools/ Makefile .github/` → **0** kết quả (guard không tồn tại). Đếm biến: `WEBKIT_TEST_DB` (158 chỗ), `WEBKIT_TEST_DB_URL` (22, chỉ 3 package: auth, sso, me). `Makefile:2`: `-e WEBKIT_TEST_DB -e WEBKIT_TEST_REDIS` — **không** có `WEBKIT_TEST_DB_URL`; `Makefile:6`: `go test ./...` không có `-p 1`. CI set cả hai biến cùng giá trị (`ci.yml:~243-245`) và dùng `-p 1`.
- Root cause: Test cũ (auth/sso/me) dùng biến riêng; bảo vệ DB production chỉ gián tiếp.
- Impact: (1) Ai set `WEBKIT_TEST_DB_URL` trỏ nhầm vào DB dev sẽ mất schema `core`. (2) `make test` với DB đã set sẽ chạy các package song song trên cùng DB (cùng DROP/CREATE schema `core`) → flake/kết quả sai, trong khi CI ép `-p 1`. (3) `make test` âm thầm **skip** auth/sso/me vì thiếu `_DB_URL` (xác nhận: `t.Skip("WEBKIT_TEST_DB_URL not set")` ở `flow_test.go:70-71`) — mất cảnh báo cho vùng bảo mật nhạy cảm nhất.
- Recommendation: Gộp về một biến (đọc `WEBKIT_TEST_DB`, giữ `_DB_URL` làm alias deprecated); thêm helper dùng chung từ chối `DROP` nếu `WEBKIT_TEST_ALLOW_DROP=1` chưa set hoặc DB không phải loại ephemeral; Makefile thêm `-p 1` khi có DB và forward cả hai biến (hoặc chỉ một).
- Alternative: schema/DB riêng theo package (template database) — L effort, chỉ đáng khi CI chậm vì `-p 1` (chưa có số đo).
- Effort: S
- Breaking change: No
- Verification: `make test` với DB set báo auth/sso/me **chạy** (không SKIP); chạy thử với `WEBKIT_TEST_DB_URL` mà không có cờ cho phép → test fail rõ ràng thay vì drop.

### [TEST-03] 44% test Go skip im lặng khi không có hạ tầng; không chỉ báo "xanh giả"
- Severity: Medium
- Priority: P2
- Confidence: High
- Status: Confirmed
- File: toàn bộ `go/internal/core/*`, `go/webkit` · Component: DX / feedback loop
- Evidence: `go test -json ./...` không DB: 572 pass, **452 skip** (4 test integration còn lại không tính). 65 `t.Skip` call; ví dụ `rbac/matrix_test.go:22` gọi `setupDB(t)` rồi mới check env.
- Root cause: Integration dùng env opt-in; không có tầng "tối thiểu bắt buộc".
- Impact: `go test ./...` cục bộ xanh nhưng không chạy auth/rbac/iam/jobs/privacy/dataio thật. CI không có bước khẳng định "số skip == 0" → nếu secret/service CI hỏng, test có thể skip mà job vẫn xanh (gate coverage 75% là lưới an toàn duy nhất, gián tiếp).
- Recommendation: Trong CI thêm kiểm tra: `go test -json` rồi fail nếu skip vì env (hoặc đặt `WEBKIT_TEST_REQUIRE_DB=1` khiến `t.Skip` thành `t.Fatal`). Cục bộ: tạo `make test-integration` bật compose Postgres/Redis riêng với DB `webkit_test`.
- Effort: S
- Breaking change: No
- Verification: Tắt service Postgres trong CI thử nghiệm → job phải đỏ.

### [TEST-04] Frontend không có coverage/threshold; một số test dựa trên jsdom canvas chưa được mock
- Severity: Medium
- Priority: P2
- Confidence: High
- Status: Confirmed
- File: `web/vitest.config.ts:19-27`; `web/package.json:14` · Component: frontend test
- Evidence: `vitest.config.ts` không có khối `coverage`; script `test` = `vitest run`; `ci.yml:433-437` chạy `npm test --if-present` và chỉ có gate bundle-size (`TOTAL -le 204800`). Log vitest: 7 dòng `Not implemented: HTMLCanvasElement's getContext()`.
- Root cause: Chỉ Go có gate.
- Impact: 73 file test/544 test nhưng không biết phần trăm hay vùng không được phủ; `webkit-app` (shell, router) và plugin frontend dễ thoái lui mà không bị phát hiện. Canvas chưa mock có thể làm test dùng chart/QR chỉ chạy nhánh fallback.
- Recommendation: Bật `@vitest/coverage-v8`, báo cáo lcov + threshold khởi điểm bằng giá trị đo hiện tại (ratchet, không đặt số "đẹp"); mock `getContext` trong `vitest.setup.ts` hoặc dùng `@napi-rs/canvas` như thông báo gợi ý.
- Effort: S
- Breaking change: No (dev dependency mới — cần cập nhật lockfile)
- Verification: `npm test -- --coverage` có báo cáo; CI fail khi tụt dưới ngưỡng.

### [TEST-05] Tên file test theo mã vòng review/ticket; khó đọc và khó truy vết
- Severity: Low
- Priority: P2
- Confidence: High
- Status: Confirmed
- File: ví dụ `go/internal/core/auth/t1_external7_test.go`, `pluginiso/p7b_test.go`, `jobs/ext_k2_test.go`, `storage/r3_review_test.go`, `webkit/ntf02_i1_test.go` · Component: test readability
- Evidence: Tìm theo mẫu `ext*_`, `<chữ><số>_`, `*_review`, `pr<số>`, `ntf`: **196/356** file test (55%). Tên hàm có ID tốt hơn (`TestAUTH05_UnknownAccountDoesSameArgonWork`, `TestRBAC03_…`) nhưng tên file không cho biết tính năng.
- Root cause: Test được thêm theo từng vòng review/finding.
- Impact: Người mới không biết test nào phủ tính năng nào; trùng lặp dễ xảy ra; mã `T-1`, `R-1`, `K2` chỉ có nghĩa trong tài liệu tiến trình đã ngoài phạm vi.
- Recommendation: Không đổi hàng loạt. Quy ước: file mới đặt theo hành vi (`login_throttle_test.go`), giữ ID finding trong comment; gộp dần khi chạm file.
- Effort: M (dần dần)
- Breaking change: No
- Verification: Review checklist/lint tên file cho file test mới.

### [TEST-06] Sleep mù và timing assertion trong test Go (nguồn flake tiềm ẩn)
- Severity: Low
- Priority: P2
- Confidence: Medium
- Status: Likely
- File: `core/jobs/ext_k2_test.go:90` (2.5s), `pluginiso/q2_guards_test.go:106` (2.5s), `pluginiso/p7b_test.go:195` (900ms), `core/jobs/t2_test.go:352` (1s), `core/auth/t1_external7_test.go:440` (50ms), `:437-439` (vòng poll không deadline), `platform/rediskit/rediskit_test.go:125` · Component: flakiness
- Evidence: 45 `time.Sleep` / 28 file test. Phần lớn là poll 5–20ms bên trong vòng có deadline (tốt). Nhưng `t1_external7_test.go:437-440`: `for f.count(...)==0 { time.Sleep(5ms) }` không có deadline (treo đến timeout 10 phút của `go test` nếu race) rồi `time.Sleep(50ms)` giả định "login đã chờ".
- Root cause: Đồng bộ bằng thời gian thay vì tín hiệu.
- Impact: Chưa có bằng chứng flake thực tế trong dữ liệu tôi có (CI đỏ gần đây chưa được phân tích nguyên nhân — Unverified). Rủi ro tăng trên runner 2 vCPU/`-race`.
- Recommendation: Thay sleep bằng poll có deadline/hook (channel, `pg_stat_activity` wait_event như đã làm ở dòng 156-161); đo flake bằng `go test -count=10` trên các file nêu trên trước khi sửa.
- Effort: S–M
- Breaking change: No
- Verification: `-count=20 -race` trên package auth/jobs/pluginiso với DB thật, 0 lỗi.

### [TEST-07] `make plugin-test` và `make test` không tái hiện CI
- Severity: Low
- Priority: P3
- Confidence: High
- Status: Confirmed
- File: `Makefile:6,46` · Component: DX
- Evidence: `Makefile:46` `plugin-test` chạy `node --test …` không `npm ci --prefix tools/webkit-plugin` → `context.test.mjs` fail `ERR_MODULE_NOT_FOUND @modelcontextprotocol/sdk` trên checkout sạch (tái hiện ở đây). `make test` không có `-race`, `-p 1`, coverage. Không có target chạy vitest/Spectral test.
- Impact: "Local xanh/đỏ" khác CI; người mới thấy 1 test fail vô cớ.
- Recommendation: Thêm `npm ci --prefix tools/webkit-plugin --ignore-scripts` vào target (hoặc in lỗi hướng dẫn), thêm `make test-ci` phản chiếu `ci.yml:246`.
- Effort: XS
- Breaking change: No
- Verification: Checkout sạch → `make plugin-test` xanh.

### [TEST-08] Thiếu fuzz/leak/property test cho bề mặt parse nhạy cảm
- Severity: Low
- Priority: P3
- Confidence: Medium
- Status: Confirmed (sự vắng mặt) / Impact Unverified
- File: `go/` (grep `func Fuzz` = 0; `goleak` = 0; `t.Parallel()` = 0) · Component: test depth
- Evidence: Chỉ `reqvalidate_test.go` dùng `testing/quick`. Không fuzz parser import (CSV/XLSX trong dataio), JWT/PASETO-like token, SCIM filter, search query, upload sniffing.
- Impact: Schemathesis phủ HTTP input nhưng không phủ parser đi qua job/file.
- Recommendation: Thêm vài `FuzzXxx` ngắn (chạy seed corpus trong `go test` thường) cho dataio parsers, SCIM filter, token/keyring parse; thêm `goleak.VerifyTestMain` cho các package có goroutine (jobs, notify, ratelimit).
- Effort: M
- Breaking change: No
- Verification: `go test -fuzz` 60s mỗi target không crash; goleak xanh.

### [TEST-09] Không xác minh được độ phủ Go thực tế và độ ổn định CI
- Severity: Info
- Priority: P3
- Confidence: —
- Status: Unverified
- Evidence: Gate 75% tồn tại (`ci.yml:247`) nhưng tôi không chạy được với DB nên không có số. CI master có 3 failure + 6 cancelled/15 run gần nhất; nguyên nhân từng lần không được phân tích (không nằm trong phạm vi).
- Recommendation: Xuất `coverage.out` summary vào job summary/artifact để theo dõi xu hướng; thống kê tỷ lệ pass-on-rerun hàng tuần.

## 5. Đề xuất điểm: **7.0 / 10**

- Đạt: kiến trúc test nhiều lớp và hiếm thấy ở dự án cùng cỡ (runtime contract validation, oasdiff, Schemathesis blocking, rolling-upgrade, isolation plugin fixtures, gate coverage đúng cách); suite chạy được xanh hoàn toàn; assertion mẫu chính xác, có test đồng thời/đường lỗi/lifecycle.
- Trừ: không có branch protection nên CI không phải cổng thật (−1.0); cách ly DB và tên biến/Makefile không nhất quán, skip im lặng 44% (−0.8); frontend không có coverage (−0.4); đọc/đặt tên, sleep mù, thiếu fuzz (−0.5); điểm số chưa kiểm chứng được phần DB (giữ thận trọng).
- Confidence: Medium (không chạy được 452 test DB, e2e, `-race`).
- Điều kiện nâng điểm: bật branch protection + required checks; guard `DROP`/gộp env/Makefile `-p 1`; CI fail khi skip bất thường; coverage frontend có ngưỡng; có số đo coverage Go và tỷ lệ flake.

## 6. Chưa xác minh được

- 452 test Go cần Postgres/Redis (auth, rbac, iam, jobs, privacy, dataio, storage, pluginiso, webkit…) và `-race`: chưa chạy.
- Playwright (mock + real), axe, Storybook a11y, Schemathesis thực chạy, k6, `plugins/_dxfix/backend`, `tools/webkit-plugin/analyzer` (module Go riêng), `create-webkit-app/test.mjs` (cần mạng).
- `context.test.mjs` (MCP) chưa chạy do thiếu dependency trong môi trường audit.
- Con số coverage Go thật; nguyên nhân 3 lần CI đỏ trên master gần đây.
- Có bằng chứng contract tests (`go/testkit/contract`, `contracts/core-api/*_test.go`) chạy trong 59 package xanh, nhưng chưa đọc từng case để đánh giá độ phủ của catalog.

## Danh sách test case còn thiếu (ưu tiên)

1. **(P0 hạ tầng)** Test/CI check "số test skip vì thiếu env = 0" (hoặc `WEBKIT_TEST_REQUIRE_DB`) — bảo đảm các test auth/rbac/iam thực sự chạy trong CI.
2. **(P1)** Test guard của helper DB: từ chối `DROP SCHEMA` khi thiếu cờ cho phép; test Makefile forward đủ biến (smoke: `make test` có DB không skip auth/sso/me).
3. **(P1)** Concurrent đa-package: test khẳng định `-p 1` là bắt buộc hoặc làm schema riêng (hiện không có kiểm tra nào ngăn chạy song song gây xung đột `core`).
4. **(P1)** Fuzz seed cho parser CSV/XLSX của dataio, SCIM filter, keyring/token parse, search query syntax, upload content sniffing.
5. **(P2)** Frontend: test coverage threshold; test error-path của `webkit-app` (401/403/429/network error ở TanStack Query, mất session giữa chừng, đổi locale theo error code); mock canvas để test thật nhánh QR/chart.
6. **(P2)** Goroutine-leak (`goleak`) cho jobs worker, notify outbox, ratelimit, MCP server khi `Shutdown`; test shutdown nhiều pha khi Redis chết giữa chừng.
7. **(P2)** Khẳng định tính nhất quán catalog `contracts/core-api` ↔ `api/core.openapi.yaml` ↔ route thực (`routes` CLI) có mặt ở mọi lần `go test` không cần DB (hiện check drift có trong `go test ./...`, nhưng cần xác nhận phạm vi).
8. **(P2)** Backward-compat plugin: test nạp plugin build bằng SDK version cũ (Compat matrix `docs/COMPATIBILITY.md`) với manifest cũ.
9. **(P3)** Đường lỗi hạ tầng: Postgres failover/timeout giữa transaction của idempotency + outbox; Redis mất kết nối khi ratelimit (fail-open vs fail-closed theo DECISIONS) — kiểm chứng bằng test có fault injection.
10. **(P3)** Test thay sleep mù (`TEST-06`) bằng hook; lặp `-count=20 -race` trong job nightly để đo flake.
