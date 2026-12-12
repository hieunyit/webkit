# webkit - kiến trúc nền (A0)

Module Go: `github.com/hieunyit/webkit` (go.mod ở gốc). Spec: `docs/spec.txt`. Build/test: `make build|test|lint` (Docker golang:1.26), DB: `make db`.

## Bản đồ gói
| Gói | Vai trò | Chủ |
|---|---|---|
| `go/module` | Hợp đồng: Module, Router, Require/Public, Permission, Deps + interface dịch vụ, Extensions | A0 |
| `go/webkit` | App: `New(cfg).UseCore(...).Use(...).Run()`; kiểm tra khởi động, migrate, HTTP, dừng êm | A0/A7 |
| `go/platform/{config,crud,db,errors,etag,httpx,idempotency,pagination,query,validate}` | API public cho module (errors/httpx là facade của bản trong `go/internal/platform`) | A0 khung, A1 mở rộng |
| `go/internal/platform/*` (middleware, log, metrics, otel, keys, mail, ratelimit, ops...) | nền tảng kỹ thuật, chỉ khung dùng | A1 |
| `go/internal/core/{auth,sso,me}` / `{iam,rbac}` / `{audit,notify,jobs,dataio,search,settings,privacy,system}` | gói lõi | A2 / A3 / A4 |
| `go/internal/migrations` | `embed` cho `core/*.sql` (`migrations.Core()`) | A0 |

Phụ thuộc một chiều: module -> `go/module` + `go/platform/*` (bề mặt public: `docs/guides/public-api.md`; mọi thứ khác nằm trong `go/internal`); core implement interface của `go/module`; `go/module` không import core. Module KHÔNG import module khác. Gói `go/platform/errors` import bằng bí danh `apierr`.

## Interface chính (`go/module`)
- `Module`: Name, Permissions, Migrations, Routes, Jobs, Events, AuditActions, Settings, Extensions, Init(ctx, Deps). Nhúng `module.Base` để có sẵn rỗng.
- `Router`: GET/POST/PUT/PATCH/DELETE/Handle/Group; mỗi route PHẢI có đúng một trong `module.Require(perms...)`, `module.Authenticated()` (chỉ cần đăng nhập, vd. /me/*; quyền theo phạm vi kiểm trong handler) hoặc `module.Public()`; tuỳ chọn `module.Scoped(func(r)(*ScopeRef,error))`. Khung tự gọi `Authz.Check` cho Require (cần `Actor` trong ctx, nếu không trả 401).
- `Deps`: `DB *pgxpool.Pool`, `Tx TxRunner`(WithTx), `Authz`(Check, ScopeFilter), `Audit`(InTx), `Users`(Get, GetMany), `Jobs`(Enqueue(ctx, tx, req)), `Events`(Publish(ctx, tx, type, data)), `Notify`(Send(ctx, tx, n)), `Settings`(Get, GetInto), `Config`, `Log`, `Clock`.
- Context: `module.WithActor(ctx, Actor)` / `ActorFrom(ctx)` do middleware xác thực (A2) đặt. `*PermissionError` (errors.Is `ErrPermissionDenied`).
- `Extensions`: Search, Ownership, Scope, ImportKinds, ExportKinds, Notifications, SavedFilters (interface/struct trong `ext.go`).
- Tuỳ chọn cho component: `ServiceProvider.Provide(*Deps)`, `RegistryAware.SetRegistry(Registry)`, `Runner.Run(ctx)`, `CoreComponent`.

## Một gói core đăng ký thế nào
Mỗi gói lõi export `func Component() module.Module` (Name kiểu `auth`, `iam`, `rbac`, `audit`... theo regex module). A7 ghép trong `cmd`:
```go
app := webkit.New(cfg).UseCore(rbac.Component(), audit.Component(), auth.Component() /*...*/).Use(inventory.Module())
```
`UseCore` khác `Use`: (1) schema `core`, MỘT bảng goose `core.goose_db_version`, migration nằm trong `go/internal/migrations/core/` (Migrations() trả nil); (2) Init trước module; (3) thứ tự đăng ký = thứ tự Provide/SetRegistry/Init.
Vòng đời `Build`: kiểm tên + trùng (quyền, job, subscription, audit action, setting key, route `METHOD path`) + route thiếu Require/Public -> lỗi khởi động; sau đó `Provide` (core điền `d.Authz`, `d.Audit`... vào Deps dùng chung) -> `SetRegistry` (core nhận toàn bộ quyền/job/event/setting/route/extension của mọi component, vd. rbac đồng bộ quyền vào DB, jobs lấy handler) -> `Init` (mỗi component nhận bản sao Deps kèm Config `modules.<name>` và Log gắn nhãn) -> `Runner.Run` (worker) + HTTP. Middleware chung gắn bằng `app.Middleware(...)`, route ngoài /api/v1 (healthz, metrics, SPA) bằng `app.Mount`.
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
`webkit.yaml` < env `WEBKIT_<KHOÁ>` (dấu chấm -> `_`, hoa). Khoá bí mật (`*secret`, `*password`, `db.url`...) trong file -> từ chối khởi động; đặt qua env (`WEBKIT_DB_URL`). Khoá chính đã có: app.name, app.base_url, app.deploy_env, app.token_prefix, locales, default_locale, http.addr, db.url, db.max_conns, features.*, migrate.on_start; module đọc `modules.<name>.*` qua `Deps.Config`. A1 mở rộng `config.Config`.

## Wiring (A7)
`cmd/server/main.go` chỉ có `webkit.New(webkit.MustLoadConfig()); app.Use(inventory.Module()); app.Run()` (đúng mẫu spec 4.1). Toàn bộ wiring lõi nằm trong `go/webkit`: `defaults.go` (13 component UseCore theo thứ tự Provide/SetRegistry/Init, tự cài khi `Run`/`RunCommand` nếu dự án chưa tự gọi `UseCore`), `serve.go` (chuỗi middleware chuẩn, mount `/healthz`, `/api/docs`, SPA với CSP chặt và header SEC-02/21, `/.well-known/security.txt`, cổng ops riêng 9090 cho `/metrics` và `/readyz` theo OPS-01), `cli.go` (lệnh `serve|migrate|partitions|create-admin|reset-mfa|anonymize-copy|routes`). Phiên bản build gắn bằng `-X github.com/hieunyit/webkit/go/webkit.Version=...`. `App.Start` (validate+connect+migrate+Build) rồi `App.Serve`; `migrations.Up` dùng chung cho app và test. Dự án thật sinh bằng `tools/create-webkit-app` (go.mod `require github.com/hieunyit/webkit`, không chứa mã khung; `--webkit-path` để trỏ checkout cục bộ khi dev/CI). Vận hành: `docs/runbook.md`.
