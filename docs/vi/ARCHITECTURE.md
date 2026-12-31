# webkit - kiến trúc nền

Module Go: `github.com/hieunyit/webkit` (go.mod ở gốc). Spec: `docs/spec.md`. Build/test: `make build|test|lint` (Docker golang:1.27), DB: `make db`.

## Bản đồ gói
| Gói | Vai trò |
|---|---|
| `go/module` | Hợp đồng: Module, Router, Require/Public, Permission, Deps + interface dịch vụ, Extensions |
| `go/webkit` | App: `New(cfg).UseCore(...).Use(...).Run()`; kiểm tra khởi động, migrate, HTTP, dừng êm |
| `go/platform/*` | API public cho module; danh sách gói và tầng ổn định ở [public-api.md](guides/public-api.md) (errors/httpx là facade của bản trong `go/internal/platform`) |
| `go/internal/platform/*` (middleware, log, metrics, otel, keys, mail, ratelimit, ops...) | nền tảng kỹ thuật, chỉ khung dùng |
| `go/internal/core/*`, `go/internal/plugins`, `coreExports` | gói lõi, xem [Component lõi](#component-lõi) |
| `go/internal/migrations` | `embed` cho `core/*.sql` (`migrations.Core()`) |

Phụ thuộc một chiều: module -> `go/module` + `go/platform/*` (bề mặt public: `docs/vi/guides/public-api.md`; mọi thứ khác nằm trong `go/internal`); core implement interface của `go/module`; `go/module` không import core. Module KHÔNG import module khác. Gói `go/platform/errors` import bằng bí danh `apierr`.

## Interface chính (`go/module`)
- `Module`: Name, Permissions, Migrations, Routes, Jobs, Events, AuditActions, Settings, Extensions, Init(ctx, Deps). Nhúng `module.Base` để có sẵn rỗng.
- `Router`: GET/POST/PUT/PATCH/DELETE/Handle/Group; mỗi route thường PHẢI có đúng một trong `module.Require(perms...)`, `module.Authenticated()` (chỉ cần đăng nhập, vd. /me/*; quyền theo phạm vi kiểm trong handler) hoặc `module.Public()`; tuỳ chọn `module.Scoped(func(r)(*ScopeRef,error))`. Khung tự gọi `Authz.Check` cho Require (cần `Actor` trong ctx, nếu không trả 401).
- `Deps`: `DB *pgxpool.Pool`, `Tx TxRunner`(WithTx), `Authz`(Check, ScopeFilter), `Audit`(InTx), `Users`(Get, GetMany), `Jobs`(Enqueue(ctx, tx, req)), `Events`(Publish(ctx, tx, type, data)), `Notify`(Send(ctx, tx, n)), `Settings`(Get, GetInto), `Config`, `Log`, `Clock`.
- Context: `module.WithActor(ctx, Actor)` / `ActorFrom(ctx)` do middleware xác thực đặt. `*PermissionError` (errors.Is `ErrPermissionDenied`).
- `Extensions`: Search, Ownership, Scope, ImportKinds, ExportKinds, Notifications, SavedFilters (interface/struct trong `ext.go`).
- Tuỳ chọn cho component: `ServiceProvider.Provide(*Deps)`, `RegistryAware.SetRegistry(Registry)`, `Runner.Run(ctx)`, `CoreComponent`.

Tuỳ chọn thử nghiệm `module.MachineOnly` cấp quyền cho route POST của máy bằng một quyền theo phạm vi `<plugin>:runner`. Tuỳ chọn tự thêm quyền này và bật xử lý yêu cầu lặp trong giao dịch. Dùng nó làm tuỳ chọn cấp quyền duy nhất. Handler phải gọi `Deps.Machines.RequireInTx` trong cùng giao dịch với thao tác được bảo vệ.

```go
r.POST("/rollfix/claim", p.claim, module.MachineOnly("rollfix:runner"))
```

Xem [fixture kiểm nâng cấp cuốn chiếu](../../tools/contract/testdata/rolling-server/main.go) để đối chiếu route và giao dịch.

## Component lõi
`go/webkit/defaults.go` ghép các component lõi bằng `UseCore` theo đúng thứ tự trong danh sách `mods` (thứ tự này là thứ tự Provide/SetRegistry/Init). Bảng dưới liệt kê đủ từng phần tử của `mods`; khi thêm hoặc bớt component, sửa `mods` và bảng này, không ghi số tổng ở nơi khác.

| Component | Nguồn | Vai trò |
|---|---|---|
| `settings` | `go/internal/core/settings` | Cài đặt hệ thống, kiểm JSON Schema do module khai báo |
| `jobs` | `go/internal/core/jobs` | Hàng đợi job Postgres (`SKIP LOCKED`), lịch cron |
| `audit` | `go/internal/core/audit` | Audit trail append-only trong giao dịch |
| `notify` | `go/internal/core/notify` | Thông báo trong ứng dụng, gửi email qua hàng đợi job |
| `mcp` | `go/internal/core/mcp` | Bề mặt MCP không trạng thái, dùng API token có phạm vi của người dùng |
| `rbac` | `go/internal/core/rbac` | Quyền, vai trò hệ thống và tuỳ chỉnh, gán quyền |
| `auth` | `go/internal/core/auth` | Đăng nhập mật khẩu và MFA, phiên phía server, CSRF, API token |
| `sso` | `go/internal/core/sso` | OIDC relying party, SCIM 2.0, endpoint quản trị SSO |
| `me` | `go/internal/core/me` | Hồ sơ cá nhân, tuỳ chọn, phiên, MFA, API token, định danh |
| `iam` | `go/internal/core/iam` | Vòng đời người dùng, lời mời, nhóm, service account |
| `dataio` | `go/internal/core/dataio` | Nhập CSV hai bước, xuất dữ liệu |
| `storage` | `go/internal/core/storage` | Kho object theo namespace (module hoặc plugin), `Deps.Storage` |
| `search` | `go/internal/core/search` | Tìm kiếm toàn cục (Ctrl+K) gộp lõi và module |
| `reporting` | `go/internal/core/reporting` | Registry dataset cho báo cáo (`module.DatasetProvider`) |
| `reports` | `go/internal/core/reports` | Dashboard đã lưu và chạy báo cáo |
| `privacy` | `go/internal/core/privacy` | Thông báo xử lý dữ liệu cá nhân có phiên bản, xác nhận đã đọc |
| `system` | `go/internal/core/system` | `/meta`, `/client-errors`, `/api/docs` |
| `plugins` | `go/internal/plugins` | Runtime plugin: đăng ký, gate bật/tắt, cô lập role và pool DB |
| `coreExports` | `go/webkit/coreexports.go` | Export kind `core.users` của chính khung |

Nguồn đối chiếu: `go/webkit/defaults.go` (danh sách `mods`).

## Một gói core đăng ký thế nào
Mỗi gói lõi export `func Component() module.Module` (Name kiểu `auth`, `iam`, `rbac`, `audit`... theo regex module). `go/webkit/defaults.go` ghép sẵn mọi component lõi (xem bảng trên); dự án không cần tự gọi `UseCore`. Dạng gọi tường minh, dùng trong test:
```go
app := webkit.New(cfg).UseCore(rbac.Component(), audit.Component(), auth.Component() /*...*/)
```
`UseCore` khác `Use`: (1) schema `core`, MỘT bảng goose `core.goose_db_version`, migration nằm trong `go/internal/migrations/core/` (Migrations() trả nil); (2) Init trước module; (3) thứ tự đăng ký = thứ tự Provide/SetRegistry/Init.
Vòng đời `Build`: kiểm tên + trùng (quyền, job, subscription, audit action, setting key, route `METHOD path`) + cấu hình cấp quyền route không hợp lệ -> lỗi khởi động; sau đó `Provide` (core điền `d.Authz`, `d.Audit`... vào Deps dùng chung) -> `SetRegistry` (core nhận toàn bộ quyền/job/event/setting/route/extension của mọi component, vd. rbac đồng bộ quyền vào DB, jobs lấy handler) -> `Init` (mỗi component nhận bản sao Deps kèm Config `modules.<name>` và Log gắn nhãn) -> `Runner.Run` (worker) + HTTP. Middleware chung gắn bằng `app.Middleware(...)`, route ngoài /api/v1 (healthz, metrics, SPA) bằng `app.Mount`.
Gói lõi cần phục vụ route lõi thì implement `Routes(r)` như module thường (path tương đối `/api/v1`). Gói lõi chỉ cung cấp dịch vụ (vd. audit) có thể không có route.
Lỗi API: luôn `apierr.Write(w, r, err)` / `httpx.Fail`; `apierr.New(code)`, `PermissionDenied`, `Validation(...)`, `apierr.Register(code, status, title)` cho mã mới.

## Migration: file và dải số
Goose, file SQL `NNNNN_mo_ta.sql` (có `-- +goose Up/Down`). Lõi dùng tên `YYYYMMDDHHMM_mo_ta.sql` (một bảng version, cho phép chạy lệch thứ tự). Chỉ động vào schema `core`; bảng số nhiều, id uuid (UUIDv7 sinh ở app), `created_at/updated_at timestamptz`, `version bigint` cho đối tượng sửa được (spec 7.1). Migration module: schema trùng `Name()`, bảng version `<schema>.goose_db_version`, FS gốc chứa `*.sql` (dùng `fs.Sub` trên `embed`), tên `YYYYMMDDHHMM_mo_ta.sql`. App tạo schema trước khi migrate; `202612010000_init.sql` chỉ tạo extension ltree, pg_trgm, citext. `migrate.on_start=false` để chạy migrate bằng Job riêng (`app.Migrate`).

## Cách test
- Unit: `make test` (hoặc `docker run ... go test ./go/<pkg>/...`, xem COMMON.md).
- Cần Postgres: `make db`, rồi `WEBKIT_TEST_DB='postgres://webkit:webkit@localhost:5432/webkit?sslmode=disable'` và chạy docker với `--network host`; test tích hợp `t.Skip` khi thiếu biến. Dùng schema/tên bảng riêng hoặc dọn dữ liệu để các agent không đụng nhau.
- Route/guard: dựng `webkit.New(&config.Config{}).UseCore/Use(...).SetDeps(func(d){ d.Authz = fake })` rồi `Build(ctx)` và gọi `Handler()` bằng httptest (xem `go/webkit/app_test.go`).
- Test đặt tên theo mã tính năng (`TestAUTH01_...`).

## Cấu hình
`webkit.yaml` < env `WEBKIT_<KHOÁ>` (dấu chấm -> `_`, hoa). Khoá bí mật (`*secret`, `*password`, `db.url`...) trong file -> từ chối khởi động; đặt qua env (`WEBKIT_DB_URL`). Khoá chính đã có: app.name, app.base_url, app.deploy_env, app.token_prefix, locales, default_locale, http.addr, db.url, db.max_conns, features.*, migrate.on_start; module đọc `modules.<name>.*` qua `Deps.Config`.

## Wiring
`cmd/server/main.go` chỉ có `app := webkit.New(webkit.MustLoadConfig()); registerPlugins(app); app.UsePlugin(extraPlugins...); app.Run()` (`registerPlugins` nằm trong `plugins_gen.go`, sinh bằng `make plugin-sync` từ manifest `plugins/*/plugin.yaml`; dự án sinh bằng `create-webkit-app` dùng `app.Use(<module>.Module())` theo spec 4.1). Toàn bộ wiring lõi nằm trong `go/webkit`: `defaults.go` (các component lõi trong [bảng trên](#component-lõi), UseCore theo thứ tự Provide/SetRegistry/Init, tự cài khi `Run`/`RunCommand` nếu dự án chưa tự gọi `UseCore`), `serve.go` (chuỗi middleware chuẩn, mount `/healthz`, `/api/docs`, SPA với CSP chặt và header bảo mật, `/.well-known/security.txt`, cổng ops riêng 9090 cho `/metrics` và `/readyz`), `cli.go` (lệnh `serve|migrate|partitions|create-admin|reset-mfa|anonymize-copy|routes`). Phiên bản build gắn bằng `-X github.com/hieunyit/webkit/go/webkit.Version=...`. `App.Start` (validate+connect+migrate+Build) rồi `App.Serve`; `migrations.Up` dùng chung cho app và test. Dự án thật sinh bằng `tools/create-webkit-app` (go.mod `require github.com/hieunyit/webkit`, không chứa mã khung; `--webkit-path` để trỏ checkout cục bộ khi dev/CI). Vận hành: `docs/vi/runbook.md`.
