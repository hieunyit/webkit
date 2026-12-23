# Framework audit — webkit (2026-12-23)

Đánh giá tĩnh, chỉ đọc (không chạy test/benchmark), thực hiện bằng 8 sub-agent trong `.claude/agents/`
(discovery → 6 chuyên môn song song → reality-checker), orchestrator kiểm chứng thêm bằng lệnh rẻ.
Không file nguồn nào bị sửa.

## 1. Tóm tắt

- **Không có phát hiện Critical. Không còn High nào sau xác minh.** Ba mục "High" ban đầu đều bị hạ hoặc loại
  (xem §3).
- Framework ở trạng thái tốt: SDK công khai hẹp và có test chặn (`go/internal/apisurface`), `go/module` không
  import `internal`, vòng đời Build/Shutdown có pha rõ ràng và ngân sách thời gian từng bước, mặc định bảo mật
  chặt (cookie `__Host-session` Secure/HttpOnly/Lax, CSRF HMAC gắn session, trusted proxies, body limit, timeout),
  CI rất đầy đủ (race + coverage 75%, oasdiff, Schemathesis fuzz, ZAP, gitleaks/govulncheck/gosec/OSV, Trivy,
  SBOM, cosign), layering web `core ← ui ← app` không vòng.
- Điểm yếu chính: nuốt lỗi kiểu `_ =` có hệ thống ở core, package `go/webkit` phình to và chuỗi middleware dựng
  lặp, trạng thái phát hành mâu thuẫn (CHANGELOG ghi 1.0.0 nhưng không có tag nào), tài liệu Getting Started và
  ARCHITECTURE.md lệch code, thiếu đo coverage frontend.

### ⚠ Việc cần xử lý ngay (không phải lỗi framework)

`README.md` trong working tree (chưa commit, +38/−209) đã bị thay bằng README của một repo khác ("Webkit
Plugins / CronHub") trỏ tới `plugins/cronhub`, `scripts/compose-test.sh` — đều không tồn tại. README ở `HEAD`
vẫn đúng. Nhiều khả năng là chỉnh sửa lạc chỗ; nên khôi phục bằng `git restore README.md` nếu không cố ý.

## 2. Điểm theo lĩnh vực

| Lĩnh vực | Đánh giá | Nguồn |
|---|---|---|
| Kiến trúc | Tốt; nợ ở `go/webkit` | audit-architect |
| Chất lượng code | Principles 7 · API 6 · Errors 7 · Types 7 · Debt 8 · Compat 4→(sau xác minh ~7) | audit-code-reviewer |
| Hiệu năng | Rủi ro thấp | audit-performance |
| Thiết kế bảo mật | Rủi ro thấp | audit-performance |
| Test | ~330 file test Go, 63 file test frontend, 8 spec Playwright; thiếu coverage FE, fuzz, migration-upgrade | audit-testing |
| Build/CI/Release | CI xuất sắc; release chưa kích hoạt; công cụ CI chưa pin hết | audit-devops |
| Tài liệu/DX | README(HEAD) ok · Docs 6 · Getting Started 5 · Examples 7 · DX 4 · API consistency 14/15 khớp | audit-docs |

## 3. Kết quả xác minh (reality-checker + orchestrator)

| ID | Ban đầu | Kết luận | Cuối | Bằng chứng |
|---|---|---|---|---|
| CODE-01/OPS-01 breaking changes trong [Unreleased] trên 1.x | High | Thiết kế có chủ đích; thiếu tài liệu | Low | DECISIONS.md:84, :454, :471; RELEASING.md:74; không có tag local lẫn origin |
| DOC-01 README sai repo | High | Chỉnh sửa working tree chưa commit, HEAD đúng | (vệ sinh repo) | `git diff --stat README.md` |
| CODE-06 open redirect qua `returnTo as any` | High? | False positive — `safeInternalPath` lọc tại chỗ đọc | — | MfaPage.tsx:33-36; EnrollMfaPage.tsx:34; lib/safePath.ts:6-19 |
| SEC-04 bỏ qua CSRF bằng header Authorization | High? | False positive — chỉ miễn khi `Bearer`, cookie+Bearer → 400, có test | — | middleware.go:371-387, 411-426; middleware_test.go:126-138 |
| SEC-03 nên dùng tiền tố `__Host-` | Low | False positive — mặc định đã là `__Host-session` | — | auth/service.go:84; middleware.go:330 |
| ARCH-04/08 authz fail-open khi tự `UseCore` | High? | Có thật nhưng router guard vẫn chặn (401/500) | Low | router.go:263, 287; serve.go:364-369 |
| CODE-05 nuốt lỗi `Events.Publish` trong tx audit | High? | Fail closed (tx abort), chỉ che nguyên nhân lỗi | Low | audit.go:753-758; jobs.go:270-271 |
| CODE-02 khoá user không cảnh báo | High? | Xác nhận | **Medium** | iam/service.go:381-394; queries/users.sql:142-154 |

## 4. Phát hiện còn hiệu lực (theo mức độ)

### Medium

| ID | Vấn đề | Vị trí | Đề xuất (công) |
|---|---|---|---|
| CODE-02 | Job inactivity đánh dấu "đã cảnh báo" trước khi gửi, nuốt lỗi; truy vấn khoá không yêu cầu đã cảnh báo → user bị khoá không báo trước | go/internal/core/iam/service.go:381-394 | Đánh dấu + gửi cùng tx; chỉ khoá khi đã cảnh báo ≥ N ngày; log lỗi (S) |
| CODE-04 | `json.Unmarshal` bỏ lỗi khi đọc dòng đã lưu → import với dữ liệu rỗng | go/internal/core/dataio/dataio.go:200,211,324,356,481; audit/audit.go:856 | Trả lỗi, đánh dấu dòng/job failed (S) |
| CODE-03 | ~50 chỗ `_ =` cho ghi DB "best effort" (session touch/delete, throttle, tokens, login) không log | go/internal/core/auth/session.go:213-225 và các chỗ tương tự | Helper `bestEffort(ctx, op, err)` có log (S) |
| CODE-07 | API client ép kiểu body thành `T`; body không phải JSON trả `string` dưới kiểu `T`; SyntaxError không bọc `ApiError` | web/packages/webkit-core/src/api/client.ts:402,410 | Bọc lỗi parse, kiểu `unknown` cho non-JSON (M) |
| ARCH-05 / P3 | Chuỗi middleware dựng 3–4 lần; mount gốc bỏ qua `App.Middleware` | go/webkit/serve.go:56-101,193,244 | Phát triển `middleware.StandardPreAuth` thành profile api/root-auth/public-static — **ACCEPT** (M) |
| ARCH-01 / P1 | `go/webkit` là god package; `App` ~35 trường; `serve()` 170 dòng | go/webkit/app.go:42-78; serve.go:32-202 | Làm P3 trước (chính là tách httpStack); **hoãn** tách pluginHost tới khi plugin quay lại (M) |
| ARCH-02 / P4 | `go/platform/batch` (public) import `go/internal/core/audit` | go/platform/batch/batch.go:56 | Đưa context-key helper vào `go/module`, giữ alias Deprecated — **ACCEPT WITH CHANGES** (S) |
| OPS-02 + DOC-06 | CHANGELOG ghi `[1.0.0] - 2026-12-12`, Helm mặc định image `:1.0.0`, `create-webkit-app` mặc định `v1.0.0` — nhưng không có tag nào → dự án sinh ra không `go mod download` được; GOPRIVATE chưa ghi | CHANGELOG.md:114; tools/create-webkit-app/index.mjs:24,69 | Hoặc đánh tag, hoặc ghi rõ "pre-release" và hướng dẫn `--webkit-path` + GOPRIVATE (S) |
| OPS-03 | Công cụ CI không pin: `govulncheck@latest`, `go-licenses@latest`, `npx spectral-cli`, `pip schemathesis`, kubeconform không tag, action `oasdiff #main`, `gosec #master` | .github/workflows/ci.yml | Pin phiên bản/digest tập trung (S) |
| OPS-04 | Dependabot chỉ docker + actions; OSV chỉ quét root go.mod | .github/dependabot.yml; osv-scanner.toml | Thêm gomod, npm; quét analyzer go.mod và package-lock (S-M) |
| OPS-05 | `npm run verify` có `check:contrast`, `check:css-vars` mà CI không chạy | web/package.json; ci.yml | Đồng bộ (S) |
| TEST-1 | Không có cấu hình coverage frontend; % coverage Go không được công bố/upload | web/vitest.config.ts; ci.yml test-go | Thêm vitest coverage + ngưỡng; upload coverage.out (S) |
| TEST-4/6 | Không có fuzz test; ~40 migration chỉ có guard test, không có test nâng cấp từ bản trước | go/platform/query, pagination, csvlist; go/internal/migrations | Fuzz parser; test migrate-from-previous (M) |
| DOC-03 | ARCHITECTURE.md:48 mô tả `main.go` dùng `Use(inventory.Module())`, thực tế dùng `registerPlugins` + `UsePlugin`; danh sách 13 core component đã cũ (17) | docs/ARCHITECTURE.md | Cập nhật, nói rõ khi nào `Use` vs `UsePlugin` (S) |
| DOC-02 | Không có LICENSE, CONTRIBUTING.md, SECURITY.md | repo root | Thêm (repo private nên Medium) (S) |
| DOC-04 | ARCHITECTURE.md, module-authoring.md chỉ có tiếng Việt; comment điều phối agent lọt vào guide | docs/guides/module-authoring.md | Bản tiếng Anh hoặc ít nhất bản đồ package; xoá comment agent (M) |

### Low

- **CODE-01 (đã hạ):** thêm 1 câu vào COMPATIBILITY.md: chính sách áp dụng từ tag `v1.0.0` đầu tiên; gộp
  [Unreleased] vào 1.0.0 hoặc đổi tên mục.
- **ARCH-04:** `lazyAuthz.Check` nên deny khi `Authz == nil` (sửa 1 dòng, serve.go:364-369).
- **CODE-05:** trả lỗi `Events.Publish` thay vì `_ =` để lộ nguyên nhân thật (audit.go:753-758).
- **ARCH-06:** trạng thái global (`SetBaseURL`, `SetMaxPageSize`, error registry) — ghi rõ "một App mỗi process".
- **ARCH-07:** dọn dẹp shutdown chia ở 3 nơi — gom thành stack `OnStop`.
- **ARCH-09 (giả thuyết):** ranh giới `core/reports` vs `core/reporting` chưa rõ.
- **CODE-08/09/10/12:** `Extra` ghi đè trường problem chuẩn; mọi `DeadlineExceeded` thành 503 "DB busy";
  `titleVI`/`RegisterI18n`/locale mặc định "vi" còn sót so với quyết định API chỉ tiếng Anh; hai helper `randBytes`
  không nhất quán.
- **PERF-01..04:** ops server :9090 chỉ có `ReadHeaderTimeout`; `IdleTimeout` 120s hard-code và WriteTimeout 30s
  có thể cắt route streaming/export (cần xác minh); S3 client không có timeout tổng; ghi chú sizing pool DB.
- **SEC-01/02/05:** ghi rõ fail-open/closed từng limiter; cảnh báo khi `networkPolicy` tắt mà trusted_proxies rộng;
  log cảnh báo khi tắt TLS verify của audit forwarder.
- **OPS-06..09:** compose publish Postgres `webkit/webkit` ra mọi interface; changeset `baseBranch: master` vs `main`;
  key test hard-code trong ci.yml; Makefile `golang:1.26` không pin digest, `make test` thiếu `-race`.
- **DOC-05/07/08:** `docs/COMMON.md` và `make obligation` không tồn tại; chưa có tài liệu tham chiếu config;
  vài danh sách lệch nhỏ.

## 5. Đề xuất kiến trúc lớn

| Đề xuất | Kết luận | Lý do / phương án đơn giản hơn |
|---|---|---|
| P1 Tách `App` thành pluginHost + httpStack | ACCEPT WITH CHANGES | Làm phần httpStack qua P3; hoãn pluginHost (plugin đang tạm dừng) |
| P2 Tách `PluginDeps` khỏi `module.Deps` | REJECT cho 1.x | Breaking SDK cho tính năng đang dừng; wrapper hiện tại đã scope quyền; đưa vào danh sách v2 |
| P3 Profile middleware một nguồn | ACCEPT | Mở rộng `StandardPreAuth`, không thêm tầng mới; giữ test route-boundary |
| P4 Hợp đồng batch/audit vào `go/module` | ACCEPT WITH CHANGES | Chỉ thêm context-key helper (MINOR), alias Deprecated |

## 6. Thứ tự đề xuất

1. Khôi phục `README.md` (nếu không cố ý).
2. Quyết định trạng thái phát hành: đánh tag v1.0.0 hoặc ghi "pre-release" + sửa COMPATIBILITY.md, create-webkit-app.
3. Sửa nhanh (S): CODE-02, CODE-04, ARCH-04, CODE-05, PERF-01, OPS-03, OPS-05.
4. Helper best-effort + log (CODE-03); bọc lỗi API client (CODE-07).
5. P3 profile middleware, rồi P4.
6. Coverage frontend, fuzz, test nâng cấp migration.
7. Tài liệu: ARCHITECTURE.md, Getting Started, config reference, LICENSE/CONTRIBUTING/SECURITY.

## 7. Phạm vi chưa phủ

- Endpoint trong `api/core.openapi.yaml` chưa đối chiếu với code; nội bộ `pluginiso` (grant DB role) và trang
  `webkit-app` chỉ xem ở mức package; PERF-02 (streaming vs WriteTimeout) và PERF-03 cần xác minh.
- Đánh giá tĩnh: không chạy test, benchmark hay công cụ quét.

## 8. Chi phí agent

| Agent | Model | Token (xấp xỉ) | Ghi chú |
|---|---|---|---|
| audit-discovery | haiku | 42k | Có vài "not found" sai, orchestrator đã sửa |
| audit-architect | sonnet | 54k | |
| audit-code-reviewer | sonnet | 42k | |
| audit-performance | sonnet | 29k | |
| audit-testing | haiku | 82k | |
| audit-devops | haiku | 70k | |
| audit-docs | haiku | 74k | Chạm giới hạn 15 lượt, báo cáo được yêu cầu nộp sớm |
| audit-reality-checker | opus | 47k | Chạm giới hạn 12 lượt; 6 mục + 4 đề xuất |
| **Tổng** | | **~440k** | Opus ≈ 11% |
