# 00 — Project Overview (Phase 0: Repository Discovery)

Ngày khảo sát: 2026-12-23 · **Phạm vi audit: `origin/master` = `2a0e09e`** ("Merge pull request #88", 2026-12-23).
`master` local đã được fast-forward trùng hoàn toàn với `origin/master` (không có commit riêng). Thay đổi local chưa commit
trước đó đã được cất vào `git stash` và **không** thuộc phạm vi audit.

> Ngữ cảnh chung cho các sub-agent Phase 1 — dữ kiện khảo sát, không phải đánh giá. Lần audit trước (snapshot cũ `f349a55`,
> chậm 241 commit) được lưu ở `docs/audit/archive/2026-12-23-f349a55/` — agent Phase 1 **không đọc** thư mục này.

## 1. Framework giải quyết vấn đề gì

`webkit` là framework dựng **ứng dụng web quản trị nội bộ** theo kiểu **modular monolith**: một binary Go
(`github.com/hieunyit/webkit`) chứa sẵn lõi (auth + MFA/WebAuthn/OIDC SSO/SCIM, IAM, RBAC, audit, jobs/outbox, notify,
search, settings, privacy, reports/datasets, import/export, storage S3, MCP) và nạp nghiệp vụ của dự án; kèm shell React
`@hieunyit/webkit-*`. Theo `AGENTS.md` hiện tại, **nghiệp vụ mới viết dưới dạng plugin** (`plugins/<id>/`, backend + frontend
cùng thư mục; tham khảo `plugins/inventory`), còn module (`app.Use`) vẫn được hỗ trợ.

**Đối tượng:** đội phát triển back-office/enterprise nội bộ; UI tiếng Việt, API chỉ tiếng Anh. Repo **private**; publish
Go module/npm/Helm **tạm dừng** (docs/RELEASING.md "CHƯA KÍCH HOẠT"); **chưa có git tag nào**. README vẫn ghi
"Phiên bản hiện tại: 1.0.0"; CHANGELOG có `[Unreleased]` (dòng 8–253) và `[1.0.0] - 2026-12-12`.

## 2. Ngôn ngữ, runtime, hệ sinh thái

| Thành phần | Công nghệ |
|---|---|
| Backend | Go 1.26 (trên máy audit chỉ có qua Docker `golang:1.26`), chi v5, pgx v5, goose, go-redis v9, OTel, Prometheus, go-oidc, go-webauthn, MCP go-sdk |
| DB / hạ tầng | PostgreSQL 16, Redis 7.2 (bắt buộc), S3-compatible, SMTP |
| Frontend | React 18/19, TypeScript, Vite, TanStack Router/Query/Table, Radix, CVA, i18next, zod v4, Storybook |
| Test | `go test` (+race, coverage gate trong CI), Vitest, Playwright, Schemathesis, promtool, Spectral, k6 (`tools/perf`, `tools/core-api-bench`) |
| Triển khai | `deploy/Dockerfile`, Helm chart `deploy/helm/webkit` |
| Tài liệu cho agent | `AGENTS.md`, `go/AGENTS.md`, `web/AGENTS.md`, `plugins/AGENTS.md`, `docs/ai/*` (INDEX, RULES, TASKS, LOOKUP, ARCHITECTURE, DEVELOPER-MCP) |

Quy mô (`wc -l`): Go non-test ~92k dòng (không tính `*.gen.go`), Go test ~50k, TS/TSX non-test ~43k; 63 file migration SQL lõi;
364 file `*_test.go`, 73 file test frontend, 9 spec Playwright, 2 benchmark Go.

## 3. Cấu trúc thư mục (thay đổi chính so với snapshot cũ được đánh dấu ★)

| Đường dẫn | Vai trò |
|---|---|
| `go/webkit` | Kernel/composition root: `New`, `Use`, `UseCore`, `UsePlugin`, `Build`, `Run`, CLI (`serve, migrate, partitions, create-admin, rotate-keys★, anonymize-copy, routes`) |
| `go/module` | Hợp đồng module/plugin SDK (Router, Deps, guards, plugin manifest, datasets, storage, human/machine tx authorization★) |
| `go/platform/*` | Helper công khai (config, db, errors, httpx, crud, validate, pagination, query, idempotency, etag, batch, upload, twophase, dataset) |
| `go/internal/core/*` | 17 core component: audit, auth, dataio, iam, jobs, mcp, me, notify, privacy, rbac, reporting, reports, search, settings, sso, storage, system |
| `go/internal/platform/*` | Hạ tầng (middleware, ratelimit, log, keys, otel, metrics, mail, pluginiso, rediskit, …) |
| `go/internal/{plugins,migrations,apisurface}` | Plugin host, migration nhúng, test chặn bề mặt API (allowlist 23 mục chuỗi) |
| `contracts/core-api` ★ | Hợp đồng core API |
| `tools/core-api-bench` ★ | Bộ benchmark core API (≈409 file mới) |
| `tools/webkit-plugin` | CLI plugin + analyzer; Context CLI / Developer MCP★ |
| `tools/create-webkit-app` | Scaffolder |
| `plugins/inventory` | Plugin tham chiếu; `plugins/_evil`, `_e2edep`, `_dxfix`★ là fixture cố ý |
| `web/packages/webkit-{core,ui,app,testkit}`, `web/apps/demo` | Frontend |
| `api/core.openapi.yaml` | Hợp đồng HTTP + Spectral |
| `.github/workflows` | `ci.yml`, `perf-nightly.yml`★, `perf-large.yml`★, `version-packages.yml` |
| `docs/` | ARCHITECTURE, spec, DECISIONS, COMPATIBILITY, RELEASING, runbook, drills, PERF, SECURITY-REVIEW, guides/* (thêm core-api★, plugin-profiles★, plugin-security-rules★, plugin-dx-verification★), architecture/*★, ai/*★, review-ext/*, progress/* (nhật ký agent) |

## 4. Entry point & luồng khởi động

`cmd/server/main.go` → `webkit.New(webkit.MustLoadConfig())` → `registerPlugins(app)` (sinh) → `app.UsePlugin(...)` → `app.Run()`
→ CLI (`go/webkit/cli.go`), `installCore()` (`defaults.go`) → `Build` (collect → plugins → Provide → Init → services → handler;
route thiếu guard làm Build lỗi) → `serve` (pre-auth chain → auth → rate limit; ops listener riêng; shutdown theo pha).

## 5. Public API

Danh sách gói công khai do `go/internal/apisurface/apisurface_test.go` cưỡng chế (agent cần tự đếm lại — các tài liệu từng ghi
15/16/18/19); HTTP `api/core.openapi.yaml` (+ `contracts/core-api`); npm exports 4 gói `@hieunyit/webkit-*` (chưa publish).

## 6. Dependency graph (mức package)

```mermaid
graph TD
  cmd[cmd/server, examples] --> webkit[go/webkit kernel]
  webkit --> core[go/internal/core/*]
  webkit --> iplat[go/internal/platform/*]
  webkit --> plugins[go/internal/plugins]
  webkit --> module[go/module SDK]
  webkit --> platform[go/platform/*]
  core --> module
  core --> platform
  core --> iplat
  platform -. facade .-> iplat
  plugins --> iplat
  plug[plugins/&lt;id&gt; backend] --> module
  wcore[webkit-core] --> wui[webkit-ui] --> wapp[webkit-app] --> demo[apps/demo]
  pfe[plugins/&lt;id&gt; frontend] --> wapp
```

## 7. Extension points & plugin system

Module (`app.Use`) và plugin (`app.UsePlugin`, manifest `plugin.yaml`, capabilities + approval, các mức cô lập, egress allow-list,
frontend slots, authorization gắn transaction cho human/machine★). Ghi nhận: memory dự án ghi "plugin tạm dừng từ 2026-12-14,
ưu tiên web base", trong khi upstream tiếp tục phát triển plugin (CronHub, human-tx) và `AGENTS.md` khuyến nghị plugin cho nghiệp vụ mới.

## 8. Test suite

364 file test Go (integration bật bằng env DB/Redis), 73 file test frontend, 9 spec Playwright, test tooling node, Spectral,
promtool, perf nightly/large trong CI.

## 9. Build & release

Makefile (Docker `golang:1.26`), CI `ci.yml` + perf workflows; release chưa kích hoạt, không tag, không image phát hành.

## 10. Backward compatibility

docs/COMPATIBILITY.md (SemVer, deprecation ≥1 MINOR); DECISIONS.md ghi các break trong [Unreleased] được chấp nhận vì chưa release.

## 11. Lịch sử Git

311 commit (2026-12-11 → 2026-12-23). Từ snapshot cũ: 241 commit, 914 file thay đổi; hướng chính: v2 hardening/acceptance,
perf budgets, review vòng 3–4 (backend/web/a11y/CI hygiene), recovery-code HMAC, human/machine transaction authorization,
storage sealing, tài liệu cho coding agent. Gần đây hầu hết thay đổi vào qua PR merge; vẫn có commit `feat`/`fix` trực tiếp trên
first-parent (2026-12-21).

## 12. Môi trường audit

- Host Linux 6.8, 16 vCPU, 31 GB RAM; Node v24.22.1; Go chỉ qua Docker (`-v webkit-gomod:/go/pkg/mod`).
- `web/node_modules` được cài lại bằng `npm ci` theo lockfile của `2a0e09e` (không đổi lockfile; npm cảnh báo một số install-script
  không được chạy theo chính sách mặc định).
- Stack dev (`docker compose`) và container của session khác có thể đang chạy — **không** dùng cho test; test cần DB/Redis sẽ skip.
- Untracked local không thuộc origin: `docs/plans/v2.md`, `.claude/` — bỏ qua khi đánh giá.

## 13. Phân công agent

| # | Vai trò | Agent | Model |
|---|---|---|---|
| 01 | Software Architect | Software Architect | sonnet |
| 02 | Framework Core | Backend Architect | sonnet |
| 03 | Code Reviewer | Code Reviewer | sonnet |
| 04 | Security | Security Architect | opus |
| 05 | Performance | Performance Benchmarker | sonnet |
| 06 | API Design | API Platform Engineer | sonnet |
| 07 | QA / Test | Test Automation Engineer | sonnet |
| 08 | DevOps | DevOps Automator | haiku |
| 09 | Technical Writer | Technical Writer | haiku |
| 10 | Developer Experience | DX Engineer | sonnet |
| 11 | Framework Researcher | Research Synthesist | sonnet |
| 12 | Reality Checker | Reality Checker | opus |
