# 14 — Improvement Roadmap (Phase 4)

Nguồn: danh sách hợp nhất R-01…R-21 (12-reality-check.md §3) và đánh giá đề xuất (§6). Ưu tiên phương án **nhỏ hơn** mà
Reality Checker khuyến nghị; các đề xuất bị đánh giá over-engineering không đưa vào roadmap (xem §6).

> **Bước 0 bắt buộc:** roadmap lập trên snapshot `f349a55`. Trước khi làm, đối chiếu từng task với `origin/master` (đi trước
> 241 commit). R-11, R-20, R-21 đã sửa upstream nên không có task; R-03 và R-10 đã sửa một phần.

Ký hiệu Effort: XS (<½ ngày) · S (≤2 ngày) · M (≤1 tuần) · L (≤3 tuần) · XL (>3 tuần).

## Giai đoạn 1 — Quick Wins

| Task | Mục tiêu | Lý do | Module | Priority | Effort | Phụ thuộc | Risk |
|---|---|---|---|---|---|---|---|
| QW-00 | Rebase audit: xác nhận trạng thái từng R-ID trên `origin/master` | Snapshot lệch 914 file | toàn repo | P0 | S | — | Thấp |
| QW-01 | Làm trạng thái phát hành trung thực | R-01 (High) | CHANGELOG.md, deploy/helm/webkit/Chart.yaml, tools/create-webkit-app, README | P0 | XS | QW-00 | Thấp |
| QW-02 | Bật branch protection cho `master` (bắt buộc PR + CI xanh) | R-05 | Cài đặt GitHub repo | P1 | XS | — | Thấp (có thể chậm hotfix) |
| QW-03 | Sửa job khoá user không hoạt động | R-06 | go/internal/core/iam/service.go, queries/users.sql | P1 | S | — | Trung bình (hành vi khoá) |
| QW-04 | Parse cấu hình strict + cảnh báo khoá lạ | R-07 | go/platform/config | P1 | S | — | Trung bình (config sai đang "chạy được" sẽ lỗi khi khởi động) |
| QW-05 | Khoá page-token: độ dài tối thiểu, sửa runbook rotation | R-04 | go/platform/config, go/webkit/storage.go, docs/runbook.md | P1 | S | — | Thấp |
| QW-06 | Gộp biến env test DB + guard opt-in `WEBKIT_TEST_ALLOW_DROP` | R-12 | test fixtures, Makefile | P2 | XS | — | Thấp |
| QW-07 | Nhãn Stable/Experimental + một nguồn danh sách gói public | R-08 | go/module godoc, docs/guides/public-api.md, COMPATIBILITY.md, README | P0 (trước tag) | XS | — | Thấp |
| QW-08 | Pin tool CI; dependabot cho gomod + npm; OSV quét đủ lockfile | R-18 | .github/workflows/ci.yml, dependabot.yml, osv-scanner.toml | P2 | S | — | Thấp |
| QW-09 | Ghi yêu cầu nén ở ingress; thêm pprof (cổng ops) + GOMEMLIMIT | R-17, PERF-03 | docs/runbook.md, deploy/helm, go/webkit/serve.go | P2 | S | — | Thấp |
| QW-10 | Thông báo lỗi có gợi ý; `--help` đủ cờ | DX-04, DX-05, DX-08 | go/webkit/router.go, config validate, tools/create-webkit-app | P2 | XS | — | Thấp (kiểm test so khớp chuỗi) |

Acceptance / Definition of Done:
- **QW-00:** bảng R-ID × {present/fixed/partial} trên origin/master được commit vào docs/audit; roadmap cập nhật.
- **QW-01:** `helm template` mặc định tham chiếu image tồn tại hoặc CHANGELOG/Chart/README ghi rõ "chưa phát hành / dùng `--webkit-path`";
  `create-webkit-app` không có `--webkit-path` báo lỗi rõ thay vì sinh go.mod trỏ tag không tồn tại. DoD: review + CI xanh.
- **QW-02:** push thẳng lên `master` bị từ chối; required checks gồm test-go, test-web, lint.
- **QW-03:** chỉ khoá khi đã cảnh báo ≥ N ngày; mark + send trong cùng tx; lỗi được log; test tích hợp cho cả nhánh gửi lỗi.
- **QW-04:** giá trị không parse được (`shutdown_delay: 20`) làm khởi động lỗi kèm tên khoá; khoá lạ được cảnh báo; test đơn vị cho từng kiểu.
- **QW-05:** khởi động production lỗi nếu khoá < 32 byte; runbook mô tả đúng hành vi rotation thực tế (hoặc hỗ trợ keyring).
- **QW-06:** một tên biến; fixture từ chối DROP trừ khi bật cờ; `make test` chuyển đủ biến.
- **QW-07:** README, COMPATIBILITY, public-api.md và allowlist `apisurface` cùng một con số; phần Experimental được loại khỏi cam kết SemVer bằng văn bản.
- **QW-08:** mọi tool CI có phiên bản cố định; dependabot mở PR cho gomod/npm.
- **QW-09:** runbook có mục nén; `/debug/pprof` chỉ trên cổng ops; Helm đặt `GOMEMLIMIT` theo limit.
- **QW-10:** lỗi thiếu guard có tên module + gợi ý; lỗi config có gợi ý `make env`, không lộ mã ticket.

## Giai đoạn 2 — Stabilization

| Task | Mục tiêu | Lý do | Module | Priority | Effort | Phụ thuộc | Risk |
|---|---|---|---|---|---|---|---|
| ST-01 | `anonymize-copy` đầy đủ: credential, MFA, recovery code, token hash, gọi `Extensions.Anonymize` của module | R-03 | go/internal/core/privacy, go/webkit/cli.go | P1 | M | QW-00 | Trung bình |
| ST-02 | Gate tương thích API: snapshot `go doc -all` (19 gói) + `.d.ts`, `git diff --exit-code` trong CI | R-02 | CI, go/, web/packages | P0 (trước tag) | S | QW-07 | Thấp |
| ST-03 | Lint expand-only cho migration core (chặn DROP/RENAME/ALTER TYPE so với merge-base) | R-10 | go/internal/migrations (tái dùng lexer guard.go) | P1 | S–M | QW-00 | Thấp |
| ST-04 | Helper best-effort có log; sửa mail mời, `json.Unmarshal`, `Events.Publish` | R-14 | core iam/dataio/audit/auth | P2 | S–M | — | Thấp |
| ST-05 | Coverage frontend + công bố coverage Go; fuzz parser (query filter, keyset, csvlist); test nâng cấp migration | Testing gaps | web/vitest.config.ts, go/platform/query, pagination, migrations | P2 | M | QW-06 | Thấp |
| ST-06 | Timeout + heartbeat cho handler của event dispatcher | R-16 | go/internal/core/jobs | P3 | S | — | Trung bình |
| ST-07 | Khôi phục headroom bundle (code-split đường khởi động) | PERF-08 | web/packages/webkit-app, apps/demo | P2 | S | — | Thấp |

Acceptance / DoD:
- **ST-01:** bản sao sau anonymize không còn hash mật khẩu/MFA/recovery/token hợp lệ; module có `Anonymize` được gọi; lỗi làm lệnh thất bại; test tích hợp.
- **ST-02:** PR đổi chữ ký export làm CI đỏ cho tới khi cập nhật snapshot có chủ ý.
- **ST-03:** migration mới chứa DROP COLUMN trong core làm CI đỏ; có cơ chế ngoại lệ có ghi lý do.
- **ST-04:** không còn `_ =` trên đường ghi DB/gửi mail mà không log; mail mời lỗi có log + metric.
- **ST-05:** vitest có ngưỡng coverage; coverage Go upload làm artifact; ≥3 fuzz target chạy trong CI ngắn; test migrate từ bản trước.
- **ST-06:** handler treo bị huỷ trước khi hết lease; có test.
- **ST-07:** initial JS ≤ 145 KB gzip (dư ≥5%).

## Giai đoạn 3 — Architecture Improvement

| Task | Mục tiêu | Lý do | Module | Priority | Effort | Phụ thuộc | Risk |
|---|---|---|---|---|---|---|---|
| AR-01 | Interface audit có tên, kiểm một lần lúc Build; hợp đồng batch-id/deferred-audit vào `go/module` | R-15 | go/module, go/webkit, core/audit, platform/batch | P3 | S | ST-02 | Thấp (thêm, không bỏ) |
| AR-02 | Test allowlist import giữa core component + bảng table-ownership | ARCH-01 (intentional, chống drift) | go/internal/core, apisurface | P3 | S | — | Thấp |
| AR-03 | Profile middleware một nguồn (api / root-auth / public-static) | ARCH-05 (audit trước), lặp chuỗi middleware | go/webkit/serve.go, internal/platform/middleware | P2 | M | — | Trung bình (bảo mật đường biên — cần test route-boundary) |
| AR-04 | Tách file theo trách nhiệm: `iam/users.go`, `rbac/handlers.go`, `storage/service.go`, `createApp.tsx` | R-19 | core iam/rbac/storage, webkit-app | P3 | M | — | Thấp (không đổi API) |
| AR-05 | Assert bất biến audit-in-tx bằng analyzer/lint (opt-in contract test sau) | CORE-03 | tools analyzer, testkit/contract | P3 | M | AR-01 | Thấp |

Acceptance / DoD:
- **AR-01:** bọc `Deps.Audit` thiếu phương thức làm Build lỗi; `go/platform/batch` không còn import `internal/core/*`.
- **AR-02:** thêm import core→core ngoài allowlist làm test đỏ.
- **AR-03:** một hàm dựng mỗi profile; mọi mount dùng profile; test route-boundary xanh, không thay đổi hành vi.
- **AR-04:** không file Go nào >800 dòng trong các package trên; `createApp()` <200 dòng; test giữ nguyên xanh.
- **AR-05:** handler ghi DB không qua `module.Write`/tx có audit bị cảnh báo.

## Giai đoạn 4 — Ecosystem & Maturity

| Task | Mục tiêu | Lý do | Module | Priority | Effort | Phụ thuộc | Risk |
|---|---|---|---|---|---|---|---|
| EC-01 | LICENSE, CONTRIBUTING, SECURITY; config reference sinh/kiểm từ `config.go`; `docs/UPGRADING.md` | R-09 | docs/, go/platform/config | P1 | M | QW-04 | Thấp |
| EC-02 | Quickstart module tuyến tính; tái cấu trúc module-authoring.md; scaffold sinh `module_test.go` + chỉ tới `webkit-plugin new --crud` | R-13 | docs/guides, tools/create-webkit-app | P2 | M | QW-10 | Thấp |
| EC-03 | Release workflow + tag đầu tiên (khi chủ dự án mở lại publish) | R-01 dài hạn | .github/workflows, RELEASING.md | P1 khi publish | L | QW-01, ST-02, ST-03, EC-01 | Trung bình |
| EC-04 | ADR định vị: "vì sao tự xây thay vì ABP/Django/Directus…", tiêu chí thêm core component | CMP-01, CMP-08 | docs/adr | P2 | S | — | Thấp |
| EC-05 | Threat model MCP; đánh giá a11y/WCAG; diễn tập backup/restore ngoài cụm | Tiêu chí bị bỏ sót (12 §8) | core/mcp, web, runbook/drills | P2 | M | — | Thấp |
| EC-06 | Tài liệu tiếng Anh cho ARCHITECTURE/module-authoring (nếu mục tiêu open-source) | DOC-04 cũ / OSS readiness | docs/ | P3 | L | EC-01, EC-02 | Thấp |

Acceptance / DoD:
- **EC-01:** ba file gốc tồn tại; config reference có kiểm tra CI đối chiếu `config.go`; UPGRADING có mục cho [Unreleased].
- **EC-02:** developer mới đi từ scaffold tới route + permission + test xanh chỉ bằng quickstart.
- **EC-03:** tag `vX.Y.Z` tạo image ký cosign + SBOM, chart và scaffold trỏ đúng phiên bản; dry-run thành công.
- **EC-04:** ADR được merge, có tiêu chí "≥2 người dùng thật" cho core component mới.
- **EC-05:** threat model MCP được review; báo cáo a11y; biên bản drill restore.
- **EC-06:** bản tiếng Anh song song, có kiểm tra link.

## Dependency graph

```mermaid
graph LR
  QW00[QW-00 rebase audit] --> QW01[QW-01 release truthful]
  QW00 --> ST01[ST-01 anonymize-copy]
  QW00 --> ST03[ST-03 expand-only lint]
  QW07[QW-07 Stable/Experimental] --> ST02[ST-02 API snapshot gate]
  QW06[QW-06 test env + guard] --> ST05[ST-05 coverage/fuzz/migration tests]
  QW04[QW-04 strict config] --> EC01[EC-01 license/config ref/upgrading]
  QW10[QW-10 error hints] --> EC02[EC-02 quickstart + scaffold test]
  ST02 --> AR01[AR-01 named audit iface]
  AR01 --> AR05[AR-05 audit-in-tx lint]
  QW01 --> EC03[EC-03 release workflow + first tag]
  ST02 --> EC03
  ST03 --> EC03
  EC01 --> EC03
  EC01 --> EC06[EC-06 English docs]
  EC02 --> EC06
  QW02[QW-02 branch protection]
  QW03[QW-03 inactivity lock]
  QW05[QW-05 page-token key]
  QW08[QW-08 CI pinning]
  QW09[QW-09 compression/pprof]
  ST04[ST-04 best-effort helper]
  ST06[ST-06 dispatcher timeout]
  ST07[ST-07 bundle headroom]
  AR02[AR-02 core import allowlist]
  AR03[AR-03 middleware profiles]
  AR04[AR-04 split files]
  EC04[EC-04 positioning ADR]
  EC05[EC-05 MCP/a11y/restore]
```

## Không đưa vào roadmap (theo 12-reality-check §6)

Tách `go/module/plugin` · `Deps.Plugin` sub-struct · schema theo component · middleware gzip trong Go (rủi ro BREACH, trùng ingress) ·
template DB theo package · đưa `mcp`/`reports` ra khỏi core · `create-webkit-app --crud` viết mới (tái dùng generator có sẵn).
Lý do: chi phí/breaking lớn, lợi ích chưa chứng minh, hoặc plugin đang tạm dừng.

## Kế hoạch 30 ngày (gợi ý)

- Tuần 1: QW-00 → QW-01, QW-02, QW-07, QW-06, QW-10.
- Tuần 2: QW-03, QW-04, QW-05, ST-02, QW-08.
- Tuần 3: ST-01, ST-03, ST-04.
- Tuần 4: EC-01, ST-05 (phần coverage + fuzz), QW-09; chạy lại audit rút gọn để đo tiến bộ.
