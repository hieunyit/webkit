# 00 — Project Overview (Phase 0: Repository Discovery)

Ngày khảo sát: 2026-12-23 · Commit HEAD: `f349a55` (branch `master`) · Người thực hiện: agent điều phối (Claude Code).

> Tài liệu này là ngữ cảnh chung cho các sub-agent ở Phase 1. Đây là dữ kiện khảo sát, không phải đánh giá.

## 1. Framework giải quyết vấn đề gì

`webkit` là framework dựng **ứng dụng web quản trị nội bộ** theo kiểu **modular monolith**: một binary Go
(`github.com/hieunyit/webkit`) chứa sẵn lõi (đăng nhập + MFA/WebAuthn/SSO OIDC, IAM, RBAC, audit, jobs/outbox,
notify, search, settings, privacy, reports/datasets, import/export, storage S3, MCP) và nạp module nghiệp vụ của
dự án; kèm shell React (`@hieunyit/webkit-*`) dựng sẵn giao diện quản trị. Dự án dùng framework viết module
(schema Postgres riêng, route, quyền, trang UI) mà không sửa lõi (nguồn: README tại `HEAD`, docs/ARCHITECTURE.md).

**Đối tượng sử dụng:** đội phát triển ứng dụng quản trị/back-office nội bộ (enterprise, tiếng Việt là ngôn ngữ UI
chính, API chỉ tiếng Anh). Repo **private**; publish Go module/npm/Helm đang **tạm dừng**; image chỉ build khi có tag
`v*` — hiện **chưa có tag nào** (local lẫn origin).

## 2. Ngôn ngữ, runtime, hệ sinh thái

| Thành phần | Công nghệ |
|---|---|
| Backend | Go 1.26 (chỉ có qua Docker `golang:1.26` trên máy audit), chi v5, pgx v5, goose, go-redis v9, OTel, Prometheus, go-oidc, go-webauthn, MCP go-sdk |
| DB / hạ tầng | PostgreSQL 16 (bắt buộc), Redis 7.2 (bắt buộc từ [Unreleased]), S3-compatible, SMTP |
| Frontend | React 18/19, TypeScript, Vite, TanStack Router/Query/Table, Radix, CVA, i18next, zod v4, Storybook 10 |
| Test | `go test` (+ race, coverage gate 75% trong CI), Vitest 4, Playwright 1.65, Schemathesis, promtool, Spectral |
| Triển khai | `deploy/Dockerfile` (distroless nonroot), Helm chart `deploy/helm/webkit` |

Quy mô (ước lượng bằng `wc -l`): Go non-test ~83k dòng, Go test ~40k dòng, TS/TSX non-test ~41k dòng, 46 file migration SQL lõi.

## 3. Cấu trúc thư mục

| Đường dẫn | Vai trò | Public? |
|---|---|---|
| `go/webkit` | Kernel/composition root: `New`, `Use`, `UseCore`, `UsePlugin`, `Build`, `Run`, CLI, serve | Có |
| `go/module` | Hợp đồng module/plugin SDK: `Module`, `Router`, `Deps`, `Require/Public/...`, plugin manifest, datasets, storage | Có |
| `go/platform/*` | Helper công khai: config, db, errors (facade), httpx (facade), crud, validate, pagination, query, idempotency, etag, batch, upload, twophase, dataset | Có |
| `go/internal/core/*` | 17 core component: auth, iam, rbac, sso, audit, jobs, notify, search, settings, privacy, reports, reporting, dataio, storage, me, system, mcp | Không |
| `go/internal/platform/*` | Hạ tầng: log, keys, otel, metrics, mail, middleware, ratelimit, pluginiso, rediskit, httpx, errors, reqvalidate, ops, longop, csvlist | Không |
| `go/internal/{plugins,migrations,apisurface}` | Plugin host, migration nhúng, test chặn bề mặt API | Không |
| `go/api/coreapi`, `go/internal/coreserver` | Code sinh từ OpenAPI (oapi-codegen) | Sinh tự động |
| `go/testkit` | Bộ test cho module (`New`, `NewWithDB`, `AuditCore`, contract) | Có |
| `cmd/server` | Binary tham chiếu (`serve, migrate, create-admin, reset-mfa, anonymize-copy, routes, partitions`) | — |
| `plugins/inventory` | Plugin tham chiếu (Go + sqlc + React); `plugins/_evil`, `_e2edep` là fixture cố ý | Ví dụ |
| `examples/hello` | Module ví dụ tối giản | Ví dụ |
| `web/packages/webkit-{core,ui,app,testkit}`, `web/apps/demo` | Thư viện frontend + app demo | Có (npm, chưa publish) |
| `tools/webkit-plugin`, `tools/create-webkit-app` | CLI plugin (+ Go analyzer), scaffolder dự án | Tooling |
| `api/` | `core.openapi.yaml` (OpenAPI 3.1) + Spectral rules | Hợp đồng HTTP |
| `deploy/` | Dockerfile, Helm chart | Triển khai |
| `docs/` | ARCHITECTURE, spec, CONVENTIONS, DECISIONS, COMPATIBILITY, RELEASING, runbook, PERF, guides/*, plans/*, review-ext/*, progress/* (nhật ký agent) | — |

## 4. Entry point & luồng khởi động

- `cmd/server/main.go`: `webkit.New(webkit.MustLoadConfig())` → `registerPlugins(app)` (sinh bởi `webkit-plugin sync`)
  → `app.UsePlugin(extraPlugins...)` → `app.Run()` → CLI dispatch (`go/webkit/cli.go`), `installCore()` (`defaults.go`).
- `Build` (go/webkit): collect → setupPlugins → Provide → SetRegistry → Init → resolve services → plugin sync → handler;
  route không có `Require/Public` làm Build thất bại.
- `serve` (go/webkit/serve.go): chuỗi middleware pre-auth → auth → rate limit; listener ops riêng `:9090`
  (`/metrics`, `/readyz`); shutdown: drain readyz → HTTP → workers → goroutine `Deps.Go` → Closer (ngược) → plugin → pool.

## 5. Public API

15 package Go công khai (docs/guides/public-api.md, chặn bởi `go/internal/apisurface`): `go/webkit`, `go/module`,
`go/platform/{batch,config,db,errors,httpx,validate,crud,etag,query,dataset,pagination,idempotency,upload,twophase}`,
`go/testkit` (+`contract`), `go/api/coreapi`. HTTP: `api/core.openapi.yaml`. npm: exports của 4 package `@hieunyit/webkit-*`.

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
  platform -- batch imports --> core
  plugins --> iplat
  wcore[webkit-core] --> wui[webkit-ui] --> wapp[webkit-app] --> demo[apps/demo]
```

## 7. Extension points & plugin system

- **Module** (`module.Module`, `app.Use`): route, quyền, migration theo schema riêng, `Extensions` (datasets, orphan collectors…), services.
- **Plugin** (`module.Plugin`, `app.UsePlugin`): manifest `plugin.yaml`, capabilities + approval hash, 3 mức cô lập
  (in-process tin cậy / DB role riêng / out-of-process), egress allow-list, frontend slots. **Plugin đang tạm dừng
  phát triển từ 2026-12-14** — ưu tiên hiện tại là làm tốt web base.
- Frontend: slot/route qua `webkit-app`, sinh `plugins_gen.ts`.

## 8. Test suite

~330 file `*_test.go` (ước lượng), 63 file test frontend, 8 spec Playwright (7 demo + 1 real-stack), test tooling node,
Spectral, promtool. Test tích hợp Go bật bằng env `WEBKIT_TEST_DB` / `WEBKIT_TEST_REDIS` (bỏ qua khi không đặt).

## 9. Build & release

- `Makefile`: build/test/lint/golangci chạy trong Docker `golang:1.26`; `gen-api`/`check-gen-api`; `plugin-*`; `promtool`.
- CI `.github/workflows/ci.yml`: lint, actionlint, oasdiff, changeset gate, Go test -race + coverage 75%, web test +
  bundle budget, Schemathesis + Playwright, e2e-real, contract fuzz, gitleaks/npm audit/govulncheck/gosec/OSV/licenses,
  image + Trivy + SBOM + cosign, ZAP.
- Release: **chưa kích hoạt** (docs/RELEASING.md). CHANGELOG ghi `[1.0.0] - 2026-12-12` + mục `[Unreleased]` chứa breaking changes.

## 10. Backward compatibility

docs/COMPATIBILITY.md: SemVer; đổi chữ ký/xoá export cần MAJOR; xoá phải `// Deprecated:` ít nhất một MINOR trước.
DECISIONS.md ghi nhận các break trong [Unreleased] được chấp nhận vì "chưa có release nào".

## 11. Lịch sử Git

70 commit từ 2026-12-11 ("webkit 1.0: modular monolith framework") đến 2026-12-17; phát triển theo "wave" do agent
thực hiện (docs/progress/*). Hướng gần đây: reports/dashboards, MCP có quản trị, OIDC hardening, UI enterprise, ổn định CI.
Kế hoạch v2 đang soạn: `docs/plans/v2.md` (chưa track).

## 12. Trạng thái working tree lúc audit

- `README.md` bị sửa chưa commit: nội dung bị thay bằng README của repo khác ("Webkit Plugins / CronHub"). Các agent
  phải đánh giá README theo **`git show HEAD:README.md`**, và ghi nhận riêng vấn đề working tree.
- `web/packages/webkit-app/src/pages/admin/audit/AuditSection.tsx` sửa chưa commit; `docs/plans/v2.md`, `.claude/` chưa track.
- `docs/audit/framework-audit-2026-12-23.md`: audit trước đó trong cùng ngày — các agent Phase 1 **không đọc** file này
  (đánh giá độc lập); Reality Checker có thể dùng để đối chiếu.

## 13. Môi trường audit

- Host: Linux 6.8, 16 CPU, 31 GB RAM. Node v24.22.1; `web/node_modules` đã cài. Go **không có trên host** → chạy qua Docker
  như Makefile (`docker run ... -v webkit-gomod:/go/pkg/mod golang:1.26`).
- Stack dev (`docker compose`: postgres, redis, mailpit) đang chạy nhưng **không** được dùng cho test tích hợp để tránh
  thay đổi dữ liệu → test Go cần DB/Redis sẽ bị skip; ghi rõ là giới hạn.

## 14. Agent sử dụng (Claude Code; tương đương `~/.codex/agents` trong yêu cầu gốc)

Agency Agents trong `~/.claude/agents/` (287 agent). Phân công:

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
