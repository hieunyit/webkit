# 14 — Improvement Roadmap (Phase 4, lần chạy 2)

Phạm vi: `origin/master` `2a0e09e`. Nguồn: danh sách hợp nhất N-01…N-22 (12-reality-check.md §4) và đánh giá đề xuất lớn (12 §6).
Ưu tiên phương án **nhỏ hơn** mà Reality Checker khuyến nghị. Các đề xuất chưa chứng minh được lợi ích lớn hơn chi phí không đưa vào roadmap.

> **Lưu ý:** 17/21 mục của roadmap lần trước vẫn còn nguyên. Roadmap này **thay thế** roadmap trong
> `docs/audit/archive/2026-12-23-f349a55/14-improvement-roadmap.md`. Task cùng nội dung giữ ý nghĩa cũ, nhưng giờ mang mã N.

Ký hiệu Effort: XS (<½ ngày), S (≤2 ngày), M (≤1 tuần), L (≤3 tuần), XL (>3 tuần).

## Giai đoạn 1 — Quick Wins (tuần 1–2)

| Task | Mục tiêu | Lý do | Module/file | Priority | Effort | Phụ thuộc | Risk |
|---|---|---|---|---|---|---|---|
| QW-01 | Bật branch protection cho `master`: bắt buộc PR, CI xanh, CODEOWNERS | N-02 (High) | Cài đặt GitHub repo | P0 | XS | — | Thấp (hotfix chậm hơn) |
| QW-02 | Làm trạng thái phát hành trung thực | N-03 | `CHANGELOG.md:254`, `deploy/helm/webkit/Chart.yaml:5-6`, `values.yaml`, `tools/create-webkit-app/index.mjs:24,42,120,833`, README | P0 | XS–S | — | Thấp |
| QW-03 | Sửa job khoá user không hoạt động | N-06 | `go/internal/core/iam/service.go:375-410`, `queries/users.sql:148-154` | P1 | S | — | Trung bình (đổi hành vi khoá) |
| QW-04 | Thoát được maintenance mode | N-07 | `go/internal/platform/middleware/middleware.go:532-540`, `go/webkit/cli.go` | P1 | S | — | Thấp |
| QW-05 | Khoá PAGE_TOKEN: độ dài tối thiểu, runbook đúng | N-09 | `go/platform/config/config.go:529-532`, `go/webkit/storage.go:52-60`, `docs/runbook.md` §2.2 | P1 | S | — | Thấp |
| QW-06 | Sửa va chạm prefix env giữa plugin | N-11 | `go/module/plugin.go:232,430-435`, `go/internal/plugins/pluginiso/secrets.go:22-40` | P1 | S | — | Trung bình (có thể đổi tên env) |
| QW-07 | Một nguồn sự thật cho danh sách gói public + nhãn Experimental | N-13 (phần API) | `apisurface_test.go`, `docs/guides/public-api.md`, `docs/COMPATIBILITY.md:88`, `README.md:41` | P0 (trước tag) | XS | — | Thấp |
| QW-08 | Sửa tài liệu lệch mã | N-13 | `docs/spec.txt` (xoá hoặc đánh dấu lỗi thời), `docs/ARCHITECTURE.md:48`, `docs/guides/module-authoring.md:5` | P1 | XS | — | Thấp |
| QW-09 | Cách ly DB trong test | N-14 | fixture auth/sso/me, `Makefile:2,6`, `go/testkit` | P2 | XS–S | — | Thấp |
| QW-10 | Thông báo lỗi và CLI có hành động cụ thể | DX-03/04/09 (N-17) | config validate, `tools/webkit-plugin/lib/{new,doctor}.mjs`, `create-webkit-app --help` | P2 | S | — | Thấp (test so khớp chuỗi) |
| QW-11 | Supply chain CI | N-16 | `.github/dependabot.yml`, `ci.yml:96` (kubeconform), promtool | P2 | XS | — | Thấp |
| QW-12 | Gate bundle một nguồn | N-20 | `ci.yml` (ngưỡng 200 KB), `web` budget script | P2 | XS | — | Thấp |

**Acceptance / Definition of Done:**
- **QW-01:** push thẳng lên `master` bị từ chối. Required checks gồm test-go, test-web, lint, contract. Kiểm bằng `gh api repos/:owner/:repo/branches/master/protection`.
- **QW-02:**
  - `helm template` mặc định tham chiếu image có thật, hoặc CHANGELOG/Chart/README ghi rõ "chưa phát hành";
  - `create-webkit-app` không có `--webkit-path` báo lỗi rõ thay vì sinh `go.mod` trỏ tới tag không tồn tại;
  - `--webkit-path` ghi đường dẫn tương đối;
  - `--help` liệt kê `--webkit-path`;
  - có test trong `tools/create-webkit-app/test.mjs`.
- **QW-03:**
  - chỉ khoá khi đã cảnh báo ≥7 ngày (`inactive_warned_at IS NOT NULL AND inactive_warned_at <= cutoff_warn`);
  - đánh dấu và gửi trong cùng tx; lỗi gửi được log, không đánh dấu;
  - test tích hợp cho nhánh gửi lỗi và nhánh chưa cảnh báo.
- **QW-04:**
  - `/auth/login`, `/auth/logout` và các bước MFA được miễn khỏi maintenance (super admin vẫn bị guard ở route quản trị);
  - có lệnh `server maintenance off`;
  - test cho cả hai.
- **QW-05:**
  - production không khởi động được nếu khoá dưới 32 byte;
  - runbook mô tả đúng cách rotation thực tế (khoá thô, không phải keyring) và cảnh báo recovery code mất hiệu lực khi gỡ khoá TOTP cũ (đúng `DECISIONS.md:677`).
- **QW-06:** manifest bị từ chối khi prefix env của plugin này là prefix của plugin khác (`inv` và `inv_x`), hoặc dùng dấu phân tách không thể là một phần của id. Có test cho cặp va chạm.
- **QW-07:** README, COMPATIBILITY, public-api.md và allowlist cùng một con số (20). Gói Experimental được loại khỏi cam kết SemVer bằng văn bản.
- **QW-08:** không còn tài liệu nào nói "không dùng Redis"; số core component khớp `go/webkit/defaults.go`; không còn comment điều phối agent trong tài liệu người dùng.
- **QW-09:**
  - chỉ còn một tên biến;
  - fixture từ chối `DROP SCHEMA` trừ khi DB có tên hoặc cờ test rõ ràng;
  - `make test` chuyển đủ biến;
  - package dùng chung DB chạy với `-p 1`.
- **QW-10:**
  - `doctor` báo `go.mod` thiếu dependency của plugin;
  - lỗi config không còn mã ticket, có gợi ý (`WEBKIT_APP_DEPLOY_ENV=dev`, `openssl rand -base64 32`, định dạng `1:<base64>`);
  - Redis được validate cùng lượt với các lỗi khác; mỗi lỗi chỉ in một lần.
- **QW-11:** dependabot mở PR cho gomod và npm; mọi image/tool trong CI có phiên bản cố định.
- **QW-12:** chỉ một nơi khai budget; gate đo tổng initial JS, không chỉ `index-*.js`.

## Giai đoạn 2 — Stabilization (tuần 2–6)

| Task | Mục tiêu | Lý do | Module/file | Priority | Effort | Phụ thuộc | Risk |
|---|---|---|---|---|---|---|---|
| ST-01 | Hoàn thiện `anonymize-copy` | N-01 (High) | `go/internal/core/privacy/privacy.go:193-231`, `queries/privacy.sql`, `go/module` (AnonymizeProvider) | P0 trước khi ai dùng lệnh | M | — | Trung bình (lệnh phá dữ liệu, cần test kỹ) |
| ST-02 | Gate tương thích chữ ký Go/TS (phương án nhẹ) | N-04 | CI: snapshot `go doc -all` cho 20 gói + `.d.ts` của 4 gói npm | P0 trước tag | S–M | QW-07 | Thấp |
| ST-03 | Config strict + config reference | N-05 | `go/platform/config/config.go:756-782`, `Validate`, docs/reference/config.md (sinh từ mã) | P1 | M | — | Trung bình (config sai đang "chạy được" sẽ lỗi khi khởi động) |
| ST-04 | Không nuốt lỗi ở thao tác nhạy cảm | N-10 | `iam/users.go:492,570,870,1366,1420`, `auth/login.go:754`, `privacy.go:723`, `dataio.go:653`, `me.go:619` | P1 | S–M | — | Thấp |
| ST-05 | Lint expand-only cho migration core | N-12 | `go/internal/platform/migrate` (guard), CI | P1 | S | — | Thấp (có thể chặn nhầm, cần allowlist) |
| ST-06 | Timeout handler và tách reclaim khỏi dispatcher | N-08 | `go/internal/core/jobs/jobs.go:645-690,1119` | P2 | M | — | Trung bình (đụng tới đồng thời) |
| ST-07 | LICENSE, SECURITY.md, CONTRIBUTING, UPGRADING; tách `[Unreleased]` theo Added/Changed/Breaking/Migration | N-15 | gốc repo, `CHANGELOG.md`, docs | P1 trước người dùng thứ hai | S | QW-02 | Thấp (LICENSE là quyết định của chủ dự án) |
| ST-08 | CI fail khi test DB bị skip ở job có service DB; coverage frontend | TEST-03/04 | `.github/workflows/ci.yml`, vitest config | P2 | S | QW-09 | Thấp |
| ST-09 | Test promtool cho 9 alert còn thiếu (5xx, p95, SLO burn, chứng chỉ) | OPS-10 | `deploy/helm/webkit` rules + tests | P2 | S | — | Thấp |

**Acceptance / DoD:**
- **ST-01:**
  - sau `anonymize-copy`, không còn password hash, MFA factor, recovery code, one-time link, known_devices, token API/SA/SCIM;
  - `identities.email_at_link`, `import_rows`, `exports_chunks` không còn email thật;
  - mọi `AnonymizeProvider` của module/plugin được gọi trong cùng tx;
  - test tích hợp seed đủ các bảng và assert từng bảng.
- **ST-02:** PR đổi chữ ký public Go/TS mà không cập nhật snapshot thì CI fail. Cập nhật snapshot cần nhãn `breaking` khi đã có tag.
- **ST-03:**
  - `server.shutdown_delay: 20` làm khởi động lỗi kèm tên key;
  - key lạ thì cảnh báo, hoặc báo lỗi khi bật strict;
  - xoá key chết (`http.max_body_bytes`, `seed.roles`) hoặc nối chúng vào mã;
  - có reference sinh tự động, CI kiểm không bị lệch.
- **ST-04:** mỗi `_ =` trên đường nhạy cảm được thay bằng log có `request_id` cùng metric, hoặc trả lỗi. Quyết định best-effort được ghi vào DECISIONS.
- **ST-05:** migration core có `DROP COLUMN`/`RENAME`/`ALTER TYPE` thì CI fail, trừ khi nằm trong allowlist có lý do.
- **ST-06:**
  - handler có `context.WithTimeout` (cấu hình được);
  - reclaim chạy ở goroutine riêng;
  - test: một subscriber treo không chặn subscriber khác.
- **ST-07:** các file tồn tại; UPGRADING có checklist (`migrate`, `webkit-plugin sync`, kiểm re-approval, client npm).
- **ST-08:** job có DB fail khi có test skip vì thiếu env; báo cáo coverage FE được upload.
- **ST-09:** `promtool test rules` phủ 29/29 alert.

## Giai đoạn 3 — Architecture Improvement (tuần 6–12, chỉ phần đã chứng minh lợi ích)

| Task | Mục tiêu | Lý do | Module/file | Priority | Effort | Phụ thuộc | Risk |
|---|---|---|---|---|---|---|---|
| AR-01 | Allowlist import giữa core component + bảng table-ownership | N-18 | test mới cạnh `apisurface`, `docs/architecture/` | P3 | S–M | — | Thấp |
| AR-02 | Interface audit có tên, kiểm lúc Build thay cho type assertion vô danh | ARCH-02 (Low) | `auth/human_tx.go:81`, `auth/service.go:145`, `webkit/router.go:320` | P3 | S | — | Thấp |
| AR-03 | Tách file/hàm lớn mà không đổi API | N-21 | `iam/users.go`, `rbac/handlers.go`, `storage.nsStore.Put`, `DataTable`, `createApp.tsx` | P3 | M | ST-04 | Thấp–Trung bình |
| AR-04 | Gom logic quyền human_tx về một nguồn (Go sinh từ SQL hoặc ngược lại), có test bảng đối chiếu | N-22 | `auth/human_tx.go`, SQL `human_require` | P2 | M | — | Trung bình |
| AR-05 | pprof trên cổng ops, GOMEMLIMIT trong Helm, ghi yêu cầu nén ở ingress | N-19 | `go/webkit/serve.go`, `deploy/helm/webkit`, `docs/runbook.md` | P2 | S | — | Thấp |

**DoD:**
- **AR-01:** thêm import core→core ngoài allowlist thì test fail. Bảng sở hữu liệt kê 81 bảng.
- **AR-02:** Build lỗi nếu `Audit` thiếu method.
- **AR-03:** không file Go nào trên 800 dòng, không hàm nào trên 150 dòng trong các module đã kể, test xanh.
- **AR-04:** test đối chiếu Go và SQL trên cùng ma trận quyền.
- **AR-05:** `/debug/pprof` chỉ có trên cổng ops; `GOMEMLIMIT` bằng khoảng 90% limit.

## Giai đoạn 4 — Ecosystem & Maturity (sau tag đầu tiên)

| Task | Mục tiêu | Lý do | Priority | Effort | Phụ thuộc | Risk |
|---|---|---|---|---|---|---|
| EC-01 | Gắn tag và phát hành thật (Go module, npm, image, chart), có release gate kiểm tag↔Chart↔CHANGELOG↔package.json | N-03, OPS-02 | P1 | M | QW-02, ST-02, ST-07, N-01 xong | Trung bình |
| EC-02 | Đo lại PERF.md end-to-end (k6 trên DB tạm riêng), gate HTTP p95 trong nightly | PERF-05 | P2 | M | — | Thấp |
| EC-03 | Biên tập lại tài liệu: getting-started tuần tự, reference sinh từ mã, tách `docs/progress`/review-ext sang khu nội bộ; quyết định ngôn ngữ (EN cho OSS) | DOC-*, DX-05 | P2 | L | QW-08, ST-03 | Thấp |
| EC-04 | Dev loop: `make dev` có hot reload Go, HTTPS dev cho SPA | DX-07 | P3 | M | — | Thấp |
| EC-05 | Bảng quyết định module hay plugin; `create-webkit-app --plugin` | DX-08 | P3 | S | (plugin đang tạm dừng theo quyết định 2026-12-14) | Thấp |
| EC-06 | ADR build-vs-buy cho job queue, SCIM, MFA/SSO | CMP-01/03 | P3 | S | — | Thấp |

## Dependency graph

```mermaid
graph TD
  QW01[QW-01 branch protection] --> EC01
  QW02[QW-02 trạng thái phát hành] --> ST07[ST-07 LICENSE/UPGRADING]
  QW02 --> EC01[EC-01 tag + phát hành thật]
  QW07[QW-07 danh sách gói public] --> ST02[ST-02 gate chữ ký Go/TS]
  ST02 --> EC01
  ST07 --> EC01
  ST01[ST-01 anonymize-copy] --> EC01
  QW09[QW-09 cách ly DB test] --> ST08[ST-08 CI skip=0 + coverage FE]
  ST04[ST-04 không nuốt lỗi] --> AR03[AR-03 tách file lớn]
  QW08[QW-08 sửa tài liệu lệch] --> EC03[EC-03 biên tập tài liệu]
  ST03[ST-03 config strict + reference] --> EC03
  QW03[QW-03 inactivity lock]
  QW04[QW-04 maintenance]
  QW05[QW-05 page token]
  QW06[QW-06 env plugin]
  ST05[ST-05 lint expand-only] --> EC01
  ST06[ST-06 timeout handler]
  AR04[AR-04 human_tx một nguồn]
  AR05[AR-05 pprof/GOMEMLIMIT/nén] --> EC02[EC-02 đo end-to-end]
```

## Không đưa vào roadmap (theo 12 §6)

- **Tách microservices** hoặc tách auth ra ngoài process: chính 01 tự loại; không có bằng chứng lợi ích.
- **ARCH-06, xây plugin thứ hai làm phép thử hợp đồng (L):** mâu thuẫn với quyết định tạm dừng plugin. Xét lại sau tag, khi có nhu cầu thật.
- **CMP-04, thu hẹp phạm vi (L):** là quyết định sản phẩm, chưa có số đo chi phí bảo trì. Ghi nhận, không xếp hạng.
- **apidiff + api-extractor đầy đủ:** dùng phương án nhẹ ST-02 trước.
- **Machine path cho human_tx:** thiếu là có chủ đích (12, INTENTIONAL DESIGN). Chỉ làm khi có use case.

## Kế hoạch 30 ngày (gợi ý)

- **Tuần 1:** QW-01, QW-02, QW-07, QW-08, QW-11, QW-12 (đều XS), cộng QW-03.
- **Tuần 2:** QW-04, QW-05, QW-06, QW-09, QW-10, bắt đầu ST-01.
- **Tuần 3:** ST-01 xong, ST-02, ST-04, ST-05.
- **Tuần 4:** ST-03, ST-07, ST-08, AR-05, rồi chạy lại audit rút gọn (chỉ N-ID) để xác nhận trước khi tính tới EC-01.
