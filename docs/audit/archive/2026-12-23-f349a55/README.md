# Comprehensive Framework Technical Audit — webkit

Ngày: 2026-12-23 · Snapshot được audit: `f349a55` (local `master`, 2026-12-17) + thay đổi chưa commit ·
Thực hiện: 1 agent điều phối + 12 sub-agent độc lập (Claude Code, Agency Agents) · Không sửa source code, không commit.

> ⚠ **Giới hạn quan trọng nhất:** `origin/master` (`2a0e09e`, 2026-12-23) đi trước snapshot **241 commit / 914 file**.
> Mọi điểm số mô tả snapshot. Reality Checker đã đối chiếu các phát hiện chính với upstream (chỉ đọc): 3 đã sửa, 2 sửa một phần.
> Khuyến nghị chạy lại audit trên `origin/master` (task QW-00).

## Danh mục báo cáo

| File | Nội dung | Agent / model |
|---|---|---|
| [00-project-overview.md](00-project-overview.md) | Phase 0 — khảo sát repo | Điều phối |
| [01-architecture.md](01-architecture.md) | Kiến trúc | Software Architect / sonnet |
| [02-framework-core.md](02-framework-core.md) | Framework core, luồng request, 12 bất biến | Backend Architect / sonnet |
| [03-code-quality.md](03-code-quality.md) | Chất lượng code, hotspot nợ kỹ thuật | Code Reviewer / sonnet |
| [04-security.md](04-security.md) | Thiết kế bảo mật phòng thủ, checklist hardening | Security Architect / opus |
| [05-performance.md](05-performance.md) | Phân tích + đo thật (benchmark, binary, bundle) | Performance Benchmarker / sonnet |
| [06-api-design.md](06-api-design.md) | Public API Go/HTTP/npm | API Platform Engineer / sonnet |
| [07-testing.md](07-testing.md) | Chiến lược test + chạy test thật | Test Automation Engineer / sonnet |
| [08-devops.md](08-devops.md) | Build, CI/CD, release, vận hành | DevOps Automator / haiku |
| [09-documentation.md](09-documentation.md) | Tài liệu, đối chiếu doc-code | Technical Writer / haiku |
| [10-developer-experience.md](10-developer-experience.md) | Hành trình developer mới (chạy scaffold thật) | DX Engineer / sonnet |
| [11-comparison.md](11-comparison.md) | So sánh ABP, Django Admin, Directus, PocketBase, Refine | Research Synthesist / sonnet |
| [12-reality-check.md](12-reality-check.md) | Xác minh chéo, hợp nhất R-01…R-21, đối chiếu upstream | Reality Checker / opus |
| [13-scorecard.md](13-scorecard.md) | Chấm điểm có trọng số | Điều phối |
| [14-improvement-roadmap.md](14-improvement-roadmap.md) | Roadmap 4 giai đoạn + dependency graph | Điều phối |
| [framework-audit-2026-12-23.md](framework-audit-2026-12-23.md) | Audit rút gọn trước đó cùng ngày (tham chiếu) | — |

## 1. Executive Summary

webkit là framework modular monolith Go + React cho ứng dụng quản trị nội bộ, có lõi enterprise đầy đủ (auth/MFA/WebAuthn/OIDC,
IAM, RBAC, audit, jobs/outbox, privacy, reports, import/export, storage, MCP). Nền kỹ thuật **vững**: public API hẹp được test
cưỡng chế, route thiếu guard làm Build lỗi, router deny mặc định, mặc định bảo mật chặt, CI rất rộng. Build/vet/gofmt/eslint sạch;
54 package Go test pass (0 fail, nhưng 48% test skip do không có DB).

Điểm yếu nằm ở **quản trị phát hành và hợp đồng tương thích** nhiều hơn ở code: nhãn 1.0.0 có ở mọi nơi nhưng chưa có tag/image
nên luồng cài đặt và scaffold mặc định hỏng (R-01, High duy nhất), commit được push thẳng lên master bỏ qua CI gate, chưa có gate
chữ ký API Go/npm. Một số lỗi đúng đắn/bảo mật mức Medium (anonymize-copy chưa đủ, khoá page-token, khoá user không cảnh báo,
config im lặng rơi về default) sửa được trong vài ngày mỗi lỗi.

**Điểm: 69.8/100 (tạm tính, ~80% bằng chứng) — Needs Improvement, sát ngưỡng Good. Kết luận: BETA READY (dùng nội bộ).**

## 2. Framework Overview

- Một binary Go (`cmd/server`: serve, migrate, create-admin, reset-mfa, anonymize-copy, routes, partitions) + SPA React nhúng.
- Module nghiệp vụ dùng `go/module` (route, quyền, migration theo schema riêng); plugin có manifest, capabilities, 3 mức cô lập (đang tạm dừng).
- PostgreSQL 16 + Redis 7.2 bắt buộc; Helm chart hardened; OpenAPI 3.1 là hợp đồng HTTP.
- Quy mô: Go non-test ~83k dòng (không tính generated/plugins; Reality Checker đo phạm vi rộng hơn được ~135k), Go test ~40k, TS ~41k.
- Lịch sử: 70 commit trong 6 ngày tại snapshot (311 trên origin), phần lớn do agent sinh theo "wave".

## 3. Architecture Diagram

```mermaid
graph TD
  subgraph Binary[Go binary]
    cmd[cmd/server] --> webkit[go/webkit kernel: Build, serve, CLI]
    webkit --> core[go/internal/core: auth iam rbac sso audit jobs notify search settings privacy reports reporting dataio storage me system mcp]
    webkit --> iplat[go/internal/platform: middleware ratelimit log keys otel metrics pluginiso ...]
    webkit --> plug[go/internal/plugins]
    core --> module[go/module SDK]
    core --> platform[go/platform public helpers]
    platform -. facade .-> iplat
    platform -- batch → audit (ngược tầng) --> core
    mods[module nghiệp vụ / plugin] --> module
  end
  spa[SPA: webkit-core → webkit-ui → webkit-app → app] -->|HTTP /api/v1, OpenAPI| webkit
  webkit --> pg[(PostgreSQL)]
  webkit --> redis[(Redis)]
  webkit --> s3[(S3)]
  webkit -->|:9090 /metrics /readyz| ops[Prometheus]
```

## 4. Overall Score

**69.75 ≈ 69.8 / 100 — Needs Improvement (sát Good).** Tạm tính; chưa có bằng chứng runtime với DB, e2e, startup. Ước lượng định hướng
cho upstream ≈ 71 (không chính thức). Chi tiết: [13-scorecard.md](13-scorecard.md).

## 5. Điểm từng hạng mục

| Hạng mục | Trọng số | Điểm |
|---|---|---|
| Architecture | 15% | 7.5 |
| Framework Core | 15% | 7.5 |
| Code Quality | 10% | 7.0 |
| Security | 10% | 7.5 |
| Performance | 10% | 7.0 |
| API Design | 10% | 7.0 |
| Testing | 10% | 7.0 |
| Developer Experience | 10% | 6.0 |
| Documentation | 5% | 6.0 (OSS: 3.5) |
| DevOps & Release | 5% | 5.5 |
| *Competitive position (không tính)* | — | *6.0, Confidence Low* |

## 6. Top 10 điểm mạnh

1. Public API hẹp, test cưỡng chế 19 gói (`go/internal/apisurface/apisurface_test.go:16-36`); `go/module` không import nội bộ.
2. Route thiếu guard làm Build lỗi (`go/webkit/router.go:94`); router deny mặc định khi thiếu actor/authz (`router.go:263,287`).
3. Nền bảo mật: cookie `__Host-session`, CSRF HMAC gắn session chỉ miễn Bearer (`middleware.go:371-426`), Argon2id có semaphore, TLS bắt buộc ở production (`config.go:513-527`).
4. Vòng đời Build theo pha và shutdown có ngân sách từng bước; `WithTx` rollback an toàn khi panic.
5. CI rộng: `-race` + coverage 75%, oasdiff, Schemathesis fuzz, ZAP, gitleaks/govulncheck/gosec/OSV, Trivy/SBOM/cosign; 45/45 action pin SHA.
6. Triển khai hardened: Dockerfile digest-pinned, distroless nonroot, `-trimpath`; Helm non-root, read-only rootfs, default-deny NetworkPolicy.
7. Test auth/RBAC chất lượng cao: role matrix toàn route, clock injection; Go 54 package pass, tooling 98/98, Spectral 11/11.
8. Error model RFC 9457 với `code` ổn định và `request_id`; header Deprecation/Sunset.
9. Vệ sinh hiệu năng DB: keyset pagination, query-budget test, cache có chặn, import `CopyFrom`; budget bundle được gate.
10. Scaffold → build → test → web build chạy thật không cần credential (`--webkit-path`); typed client sinh từ OpenAPI.

## 7. Top 10 điểm yếu

1. **R-01 (High)** — "1.0.0" khắp nơi nhưng chưa có tag/image/module/npm: Helm mặc định kéo image không tồn tại, scaffold mặc định trỏ tag không tồn tại.
2. **R-05** — commit push thẳng lên master bỏ qua CI gate (chính snapshot có vitest đỏ được push thẳng).
3. **R-02** — không có gate tương thích chữ ký Go/npm dù COMPATIBILITY cam kết "chỉ thêm".
4. **R-08** — số gói public mâu thuẫn (15/16/18/19); `go/module` ≥165 khai báo trộn plugin/dataset/storage chưa phân tầng ổn định.
5. **R-03** — `anonymize-copy` giữ hash mật khẩu, MFA, recovery code, token hash; bỏ qua dữ liệu module.
6. **R-04** — khoá page-token thô, không min length, ký cả link tải; runbook rotation mô tả hành vi không có.
7. **R-06** — job khoá user không hoạt động có thể khoá mà không cảnh báo.
8. **R-07** — getter cấu hình im lặng rơi về default khi parse lỗi; khoá viết sai bị bỏ qua.
9. **R-09** — thiếu LICENSE/CONTRIBUTING/SECURITY, config reference, upgrade guide; guide chỉ tiếng Việt.
10. **R-12/R-13** — 48% test Go skip khi không có DB, hai tên env, `DROP SCHEMA` không guard; scaffold không có CRUD/test, guide dạng phụ lục ticket.

## 8. Các vấn đề Critical và High

- **Critical: không có.**
- **High: R-01** — trạng thái phát hành không nhất quán (gộp OPS-02, API-05, DX-02). Bằng chứng: `CHANGELOG.md:114`,
  `deploy/helm/webkit/Chart.yaml:5-6`, `tools/create-webkit-app/index.mjs:120,132`, `git tag` rỗng (local và origin). Còn trên upstream. Task QW-01.
- Các mục ban đầu High đã hạ sau xác minh: API-02, DOC-01, DOC-02, OPS-01 → Medium; TEST-01 → Low (đã sửa upstream). Xem 12 §2.

## 9. Technical Debt Summary

Hotspot: `iam/users.go` (1589 dòng), `rbac/handlers.go`, `storage/service.go` (`nsStore.Put` 200 dòng), `sso/{sso,scim}.go`,
`platform/batch/batch.go`, `createApp.tsx` (hàm 634 dòng). 37 hàm >100 dòng; 277 `_ =`; helper LIKE-escape lặp 3 lần; mã ticket/wave trong
tên test và tài liệu. Nợ **không** cần viết lại — tách file và helper là đủ (AR-04, ST-04). SQL xuyên component trên schema `core` là
**intentional design**, chỉ cần test chống drift (AR-02).

## 10. Performance Summary

Đo thật (Go 1.26.12, Xeon E5-2696 v4, load 9–16 do session khác — số CPU chỉ tham khảo): validate request ~29 µs/GET, 51–69 µs/POST
(allocs POST 94 so với 66 trong PERF.md — hồi quy Likely); Argon2 20 MB/op; binary 66,2 MiB / 48,0 MiB stripped; initial JS 151,98 KB gzip
so với budget 152 KB. Không đo được startup và HTTP/DB end-to-end (cần DB). Rủi ro: không nén ở app/ingress chưa được yêu cầu (~3,1× JS),
không pprof/GOMEMLIMIT, budget sát trần. Không có bottleneck nghiêm trọng đã đo.

## 11. Security Summary

Không có lỗ hổng Critical/High sau xác minh. Nền tốt (xem điểm mạnh 3, 5, 6); các fix của review trước có mặt. Cần sửa: R-03 anonymize-copy,
R-04 khoá page-token, R-06 khoá user, R-11 `deploy_env` (HEAD; đã sửa upstream), R-18 pin tool CI/dependabot. Chưa phân tích riêng threat
model MCP; chưa có kết quả scanner thực tế trên HEAD. Checklist hardening: 04-security.md.

## 12. Developer Experience Summary

Time-to-first-success ước ~10–15 phút với `--webkit-path` và checkout đã build. Lỗi startup tốt (gom lỗi, nêu env). Ma sát: luồng mặc định
hỏng (R-01), project sinh ghim đường dẫn tuyệt đối, scaffold không có CRUD/test, guide không tuyến tính, không UPGRADING, không hot reload Go.

## 13. Competitive Position

So với ABP, Django + Admin, Directus, PocketBase, Refine (11-comparison.md; nhiều số liệu ngoài chưa xác minh): lợi thế là auth/MFA/SSO/IAM/
audit/privacy miễn phí trong lõi, hợp đồng route↔spec↔permission được test hai chiều, một binary nhúng SPA, cô lập plugin bằng DB role.
Thiếu: release công khai, cộng đồng, case study, ADR định vị "vì sao tự xây". Lõi rộng (17 component) cho một dự án tiêu thụ — giả thuyết,
cần dữ liệu sử dụng trước khi cắt bớt.

## 14. Quick Wins

QW-01 trạng thái phát hành trung thực (XS) · QW-02 branch protection (XS) · QW-07 nhãn Stable/Experimental + một nguồn danh sách gói (XS) ·
QW-06 gộp env test + guard DROP (XS) · QW-10 thông báo lỗi có gợi ý (XS) · QW-03/04/05 sửa R-06/R-07/R-04 (S mỗi mục) · QW-08 pin tool CI (S).

## 15. Recommended Roadmap

4 giai đoạn, 28 task, dependency graph Mermaid: [14-improvement-roadmap.md](14-improvement-roadmap.md). Bắt đầu bằng QW-00 (đối chiếu upstream).

## 16. Production Readiness

**Có điều kiện, cho triển khai nội bộ do đội lõi vận hành.** Điều kiện: đặt `deploy_env` đúng chuỗi `production` (snapshot) hoặc dùng upstream;
build image từ source (chưa có image phát hành); bật nén ở ingress; bật observability Helm (đang tắt mặc định); diễn tập restore backup;
không dùng `anonymize-copy` cho staging cho tới khi ST-01 xong. Chưa có bằng chứng runtime với DB trong audit này.

## 17. Open-source Readiness

**Chưa sẵn sàng.** Không LICENSE/CONTRIBUTING/SECURITY/CoC, chưa release/tag, tài liệu chính chỉ tiếng Việt, guide mang mã ticket nội bộ,
repo private, bus factor thấp (2 danh tính commit, phần lớn code do agent).

## 18. Enterprise Readiness

Tính năng enterprise (SSO/SCIM, MFA, RBAC, audit có chuỗi, privacy, Helm hardened, supply-chain CI) **đủ cho dùng nội bộ**. Chưa đủ cho
khách hàng bên ngoài: chưa có hợp đồng tương thích được gate, chưa có release, chưa có upgrade guide, hỗ trợ phụ thuộc một nhóm nhỏ.

## 19. Những thông tin chưa thể xác minh

- Test tích hợp với Postgres/Redis (389 test skip), Playwright e2e, Schemathesis, `-race`, coverage thực tế.
- Startup time, latency/RPS end-to-end, Core Web Vitals; header nén thực tế ở ingress.
- Branch protection và trạng thái CI trên GitHub; kết quả scanner trên HEAD.
- Trạng thái chi tiết của 914 file thay đổi trên `origin/master`; vitest xanh upstream chỉ suy luận từ commit.
- Số liệu so sánh framework ngoài (một số phiên bản/ngày chưa xác minh); hành vi runtime của dispatcher event.

## 20. Kết luận cuối cùng

webkit có **kiến trúc và nền bảo mật tốt hơn mức thường thấy ở một dự án 1–2 tuần tuổi**, nhưng **chưa có quy trình phát hành và hợp đồng
tương thích thực sự**. Nên giữ kiến trúc hiện tại, tập trung vào quản trị phát hành và một nhóm nhỏ lỗi đúng đắn/bảo mật.

### Trả lời trực tiếp

- **Đã đủ tốt để dùng thực tế chưa?** Có, cho ứng dụng nội bộ do chính đội phát triển framework vận hành (beta). Chưa, cho đội khác hoặc bên ngoài.
- **Sẵn sàng phát hành 1.0 chưa?** Chưa. Cần trước tag: R-01 (QW-01), R-02 (ST-02), R-08 (QW-07), R-10 (ST-03), R-09 một phần (UPGRADING).
- **Có module nào cần viết lại không?** Không có bằng chứng cần viết lại. Cần sửa có phạm vi: `privacy` anonymize-copy (ST-01), job inactivity
  của `iam` (QW-03), parse config (QW-04); tách file `iam/users.go`, `createApp.tsx` (AR-04) mà không đổi API.
- **Tiếp tục kiến trúc hiện tại hay cải tổ?** Tiếp tục. Các đề xuất cải tổ (tách `go/module/plugin`, `PluginDeps`, schema theo component, đưa
  `mcp`/`reports` ra ngoài) bị Reality Checker đánh giá là over-engineering ở thời điểm này.
- **Điểm yếu lớn nhất?** Quản trị phát hành: nhãn 1.0.0 không có thật làm hỏng luồng cài đặt mặc định, master nhận push thẳng, chưa gate API Go/npm.
- **Lợi thế lớn nhất?** Lõi enterprise đầy đủ (auth/MFA/SSO/IAM/audit/privacy) với mặc định an toàn và guard fail-closed được test, trong một binary.
- **5 việc quan trọng nhất cần làm ngay:** (1) QW-01 làm trung thực trạng thái phát hành; (2) QW-02 bật branch protection; (3) QW-07 + ST-02 phân
  tầng Stable/Experimental và gate snapshot API; (4) QW-03/QW-04/QW-05 sửa khoá user, config strict, khoá page-token; (5) ST-01 hoàn thiện anonymize-copy.
- **Nếu chỉ có 30 ngày?** Tuần 1: QW-00, QW-01, QW-02, QW-07, QW-06, QW-10. Tuần 2: QW-03/04/05, ST-02, QW-08. Tuần 3: ST-01, ST-03, ST-04.
  Tuần 4: EC-01, coverage FE + fuzz, QW-09, chạy lại audit rút gọn.
- **Có nên dùng cho dự án enterprise không?** Dự án enterprise **nội bộ** do chính đội nắm framework: có, với điều kiện ở §16. Dự án của đội/khách
  hàng khác: chưa, cho tới khi có release, gate tương thích, upgrade guide và LICENSE.

### Kết luận readiness

- [ ] READY FOR PRODUCTION
- [ ] READY WITH CONDITIONS
- [x] **BETA READY** — dùng nội bộ có điều kiện; không phát hành 1.0 công khai
- [ ] ALPHA READY
- [ ] NOT READY
- [ ] INSUFFICIENT EVIDENCE

## Phụ lục — Điều phối và môi trường

- Agent: 11 agent Phase 1 chạy song song (opus cho Security; sonnet cho Architect, Core, Code, Perf, API, QA, DX, Research; haiku cho DevOps,
  Docs) + Reality Checker (opus). Mỗi agent ghi một file riêng; agent DX không ghi được file `.md` trong môi trường của nó nên điều phối lưu thay.
- Chỉ agent QA chạy test; Performance đo trong cửa sổ không có test/build khác của audit (vẫn có tải từ session khác trên host).
- Lệnh đã chạy: `go build`/`go vet`/`gofmt` (Docker `golang:1.26`), eslint, `go test` không DB, vitest, `node --test`, 2 benchmark Go,
  build `cmd/server` vào scratch, `npm run build` + `check:budget` (ghi `dist/` đã gitignore), scaffold vào scratch. Không dùng DB dev, không
  docker compose, không publish/deploy, không đổi dependency/lockfile. `git status` sau audit chỉ thêm `docs/audit/`.
- Working tree: `README.md` bị thay bằng README của repo khác (CronHub) — chưa commit, **không phải lỗi framework**; nên kiểm tra và khôi phục nếu không cố ý.
