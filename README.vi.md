# webkit

[English](README.md) · **Tiếng Việt**

webkit là khung (framework) dựng ứng dụng web quản trị nội bộ theo kiểu **modular monolith**: một binary Go
(`github.com/hieunyit/webkit`) chứa sẵn lõi (đăng nhập, IAM, RBAC, audit, jobs, import/export, privacy...) và
nạp các module nghiệp vụ của bạn, cộng một shell React (`@hieunyit/webkit-*`) dựng sẵn giao diện quản trị theo mockup
chuẩn. Dự án mới viết module nghiệp vụ (schema Postgres riêng, route, quyền, trang UI) mà không phải sửa lõi.

> Bản phát hành: **1.1.1** (tag `v1.1.1`; Go module và image `ghcr.io/hieunyit/webkit`). Gói npm và Helm chart **chưa publish**, nên
> dự án mới cần một checkout của repo này (`--webkit-path` cho `create-webkit-app`). Thay đổi: [CHANGELOG](CHANGELOG.md); quy trình: [phát hành](docs/vi/RELEASING.md).

## Tính năng

| Nhóm | Có gì |
|---|---|
| Xác thực | Mật khẩu (argon2), MFA TOTP và passkey (WebAuthn), API token cá nhân và service account, SSO OpenID Connect (PKCE, back-channel logout), SCIM v2 provisioning, chống dò mật khẩu theo (tài khoản, IP) |
| IAM / RBAC | User, group, service account; vai trò hệ thống và vai trò tuỳ chỉnh; quyền theo phạm vi (scope) của module; chặn tự leo quyền |
| Audit | Ghi audit trong cùng transaction với thao tác; chuỗi hash HMAC chống sửa (`audit.tamper_evidence: hash_chain`); retention, partition theo tháng |
| Jobs / events | Hàng đợi job trong Postgres (retry, cron, huỷ, tiến độ), event outbox, đánh thức bằng `LISTEN/NOTIFY`; payload email được seal |
| Dữ liệu | Import CSV (dry-run, upsert theo khoá tự nhiên), export, tìm kiếm Ctrl+K, bộ lọc đã lưu |
| Privacy | Thông báo quyền riêng tư (gate), xuất dữ liệu cá nhân (DSAR), ẩn danh hoá, `anonymize-copy` cho DB non-prod |
| Bulk actions | `POST /<collection>:batch<Action>`: hành động sửa đối tượng có version nhận `items: [{id, version}]`, hành động khác nhận `ids` (một số nhận `filter`); DataTable chọn nhiều dòng, thanh thao tác hàng loạt |
| Admin UI | Shell React: người dùng, nhóm, vai trò, audit, jobs, import, cài đặt hệ thống, inbox thông báo; i18n vi/en; Storybook có kiểm tra axe |
| Observability | `/metrics` Prometheus trên cổng ops riêng, OpenTelemetry tracing, log có che dữ liệu nhạy cảm, dashboard Grafana và PrometheusRule trong Helm chart |

## Giới hạn sử dụng

- **Plugin không phải sandbox.** Plugin `trusted` và `isolated` chạy trong cùng tiến trình với lõi; cách ly chỉ giới hạn tác hại
  của plugin lỗi. `isolation: remote` chưa có trong bản này. Chỉ chạy plugin bạn tin cậy ([hướng dẫn cách ly](docs/vi/guides/plugin-isolation.md)).
- **Audit không chống sửa mặc định.** `audit.tamper_evidence` mặc định là `none`. Production nên đặt `hash_chain` và
  `WEBKIT_KEYS_AUDIT_HMAC` ([chuỗi hash audit](docs/vi/guides/audit-hash-chain.md)).
- **Ghi có audit chậm hơn khi bật `hash_chain`.** Các lần ghi được tuần tự hoá. Đo trên một máy dev được khoảng 200–245 ghi
  mỗi giây. Con số 600–1.000 mỗi giây cho production là ước lượng, chưa đo ([PERF](docs/PERF.md)).
- **Không có multi-tenant.** Mã nguồn không có `tenant_id`. Scope là phạm vi quyền theo dữ liệu nghiệp vụ, không phải ranh giới
  giữa các tổ chức. Cần tách dữ liệu giữa khách hàng thì phải thiết kế thêm ở module.
- **Helm chart không có HPA.** Số pod do `replicaCount` quyết định (mặc định 2). Nếu số pod tối đa lớn hơn `replicaCount + 1`
  (cộng surge), đặt `config.db.expected_replicas` bằng số pod tối đa, vì ngân sách kết nối Postgres tính theo giá trị này.
  Có plugin và quá 10 pod thì tăng cả `plugins.max_pods` rồi chạy lại `migrate`
  ([tham chiếu cấu hình](docs/vi/reference/config.md)).
- **PostgreSQL và Redis là bắt buộc.** `serve` từ chối khởi động khi thiếu `WEBKIT_REDIS_URL`. PostgreSQL là nguồn dữ liệu gốc
  ([Redis](docs/vi/guides/redis.md)).

## Kiến trúc

```
cmd/server (main của bạn)
  webkit.New(webkit.MustLoadConfig()) + registerPlugins(app) + app.Run()   // plugin: plugins/*, sinh bởi make plugin-sync
      │
      ├── lõi (go/internal/core/*, go/internal/plugins): danh sách đầy đủ ở docs/vi/ARCHITECTURE.md, mục "Component lõi"
      │      ▲ implement interface của go/module
      └── module nghiệp vụ ──► chỉ import go/module + go/platform/* (bề mặt public)
             mỗi module: schema Postgres riêng, migration goose riêng, route /api/v1/..., quyền, audit action, extension
```

- **Hợp đồng module** nằm ở `go/module`: `Module` (nhúng `module.Base`), `Router` (mỗi route phải khai đúng một trong
  `module.Require(...)`, `module.Authenticated()`, `module.Public()`), `Deps` (DB, Tx, Authz, Audit, Jobs, Events,
  Notify, Settings, Config...), `Extensions`. Chi tiết: [docs/vi/ARCHITECTURE.md](docs/vi/ARCHITECTURE.md).
- **Bề mặt API public** là các gói Go liệt kê trong bảng có cột tầng (Stable / Experimental / Test-support) ở
  [docs/vi/guides/public-api.md](docs/vi/guides/public-api.md). Mọi thứ khác nằm trong `go/internal` và có thể đổi bất kỳ lúc nào.
- API theo OpenAPI-first: `api/core.openapi.yaml` sinh model Go (`make gen-api`) và type TypeScript (`npm run gen:api`);
  spec của module được gộp vào `/api/docs`.

## Bắt đầu nhanh

Chạy lần đầu, từng bước kèm kết quả mong đợi: [docs/vi/getting-started.md](docs/vi/getting-started.md).

Yêu cầu: Docker, Node.js ^22.22.2, ^24.15.0 hoặc ≥ 26 (CI dùng 26), Go ≥ 1.26 (CI và image dùng 1.27; hoặc dùng image `golang:1.27` qua `make`). Phiên bản chi tiết:
[docs/vi/COMPATIBILITY.md](docs/vi/COMPATIBILITY.md).

### Cách nhanh: `make dev`

```sh
make dev                                  # .env.dev với khoá cục bộ, Postgres/Redis/Mailpit, migrate, API :8080 + Vite :5173
make admin EMAIL=you@example.com          # terminal thứ hai: in link mời (cũng có trong Mailpit, http://localhost:8025)
```

Mở link, rồi mở http://localhost:5173 (dùng `localhost`, không dùng `127.0.0.1`: lệnh ghi phải đến từ `app.base_url`). Go chạy
trong image `golang:1.27`, nên chỉ cần Docker, Node.js và `openssl`. `.env.dev` chứa khoá ngẫu nhiên chỉ dùng cho máy này
(git bỏ qua); xoá file để sinh khoá mới. Từng bước cũng là một target: `env`, `dev-services`, `migrate`, `dev-server`,
`dev-web`. Các bước dưới đây làm cùng việc đó bằng tay.

### 1. Hạ tầng dev

```sh
docker compose up -d db redis mailpit   # Postgres 16 (localhost:5432, user/pass/db = webkit) + Mailpit (SMTP :1025, UI http://localhost:8025) + Redis 7.2 (localhost:6379)
make db                       # chỉ Postgres (chạy server cần thêm Redis: docker compose up -d redis)
```

### 2. Build và test Go (chạy trong Docker, không cần cài Go)

| Lệnh | Việc |
|---|---|
| `make build` | `go build ./... && go vet ./...` |
| `make test` | `go test ./...`, hoặc chỉ `PKG=...` (test cần DB chạy khi có `WEBKIT_TEST_DB`) |
| `make lint` | gofmt + go vet + `make golangci` (golangci-lint v2.16.0, `.golangci.yml`) |
| `make gen-api` / `make check-gen-api` | sinh lại / kiểm tra `go/api/coreapi/models.gen.go` |
| `make tidy` | `go mod tidy` |

Test cần database, chạy với Postgres của compose (dùng database riêng, không dùng `webkit`):

```sh
docker compose exec -T db createdb -U webkit webkit_test   # một lần
WEBKIT_TEST_DB='postgres://webkit:webkit@localhost:5432/webkit_test?sslmode=disable' make test
```

`make` dùng `--network host` cho container (`DOCKER_NET`). Trên Docker Desktop (macOS/Windows) truyền `DOCKER_NET=` và
dùng `host.docker.internal` thay cho `localhost`.

### 3. Chạy server demo (lõi + plugin `plugins/inventory`)

Cấu hình đọc từ `webkit.yaml` (đổi bằng `WEBKIT_CONFIG`), env `WEBKIT_<KHOÁ>` ghi đè. Bí mật chỉ đặt qua env.
Key lạ, giá trị sai kiểu hoặc khoá page token ngắn hơn 32 byte làm app từ chối khởi động (`config.strict` mặc định `true`; phạm vi và ngoại lệ ở [tham chiếu cấu hình](docs/vi/reference/config.md), xử lý ở [runbook](docs/vi/runbook.md#20c-cảnh-báo-cấu-hình-lúc-khởi-động)).
Keyring TOTP, CSRF và cookie SSO có dạng `<phiên bản>:<base64 32 byte>`; `WEBKIT_KEYS_PAGE_TOKEN` là một chuỗi bí mật, không đánh phiên bản:

```sh
k() { echo "1:$(openssl rand -base64 32)"; }
export WEBKIT_DB_URL='postgres://webkit:webkit@localhost:5432/webkit?sslmode=disable'
export WEBKIT_KEYS_PAGE_TOKEN="$(openssl rand -base64 32)"
export WEBKIT_KEYS_TOTP="$(k)" WEBKIT_KEYS_CSRF="$(k)" WEBKIT_KEYS_SSO_COOKIE="$(k)"
export WEBKIT_SMTP_URL='smtp://localhost:1025?tls=none'   # Mailpit; tls=none chỉ hợp lệ khi app.deploy_env=dev
export WEBKIT_REDIS_URL='redis://localhost:6379/0'         # bắt buộc khi serve (docs/vi/guides/redis.md)
export WEBKIT_APP_BASE_URL='https://localhost:4174'        # địa chỉ trình duyệt sẽ mở (bước 4); link mời của create-admin dùng địa chỉ này

go run ./cmd/server migrate                                   # lõi + plugin: tạo role webkit_plugin_inventory (dev: mật khẩu dẫn xuất)
go run ./cmd/server create-admin admin@example.test "Admin"   # in ra link mời để đặt mật khẩu
go run ./cmd/server serve                                     # :8080 (API, SPA, /api/docs), ops :9090 (/metrics, /readyz)
```

Lệnh CLI khác: `partitions`, `reset-mfa`, `anonymize-copy`, `rotate-keys`, `audit-verify`, `routes` (xem [docs/vi/runbook.md](docs/vi/runbook.md)).

### 4. Web

```sh
cd web
npm ci
npm run build                                  # build các gói + apps/demo/dist
npm run dev -w @hieunyit/webkit-demo             # Vite dev server ở :5173, proxy /api tới :8080 (đổi bằng WEBKIT_API)
npm run storybook                              # Storybook của @hieunyit/webkit-ui
```

Vite dev server đủ để dùng giao diện với server ở bước 3 khi `WEBKIT_APP_BASE_URL=http://localhost:5173`: cookie phiên luôn
`Secure`/`__Host-`, và Chromium, Firefox vẫn giữ nó trên `http://localhost` vì đây là ngữ cảnh an toàn. Tên máy khác thì cần
HTTPS: script `web/e2e/real/serve.mjs` phục vụ bản build của SPA qua HTTPS (chứng chỉ tự ký, proxy `/api` tới Go). Giữ server
ở bước 3 đang chạy (đã đặt `WEBKIT_APP_BASE_URL=https://localhost:4174`) và mở terminal thứ hai:

```sh
cd web && E2E_API=http://127.0.0.1:8080 node e2e/real/serve.mjs   # mở https://localhost:4174
```

Nếu đổi cổng API bằng `WEBKIT_HTTP_ADDR`, đổi cả `E2E_API`. Hoặc đặt `WEBKIT_WEB_DIR=web/apps/demo/dist` để server Go tự phục vụ SPA (như trong image Docker); khi đó `WEBKIT_APP_BASE_URL` phải là địa chỉ bạn mở.

### 5. Tạo dự án mới: `create-webkit-app`

```sh
node tools/create-webkit-app/index.mjs my-app --module orders --webkit-path . --dir ../my-app
```

Cờ tuỳ chọn: `--go-module example.com/my-app`, `--base-url https://my-app.example.com`, `--primary '#2563eb'`, `--owner @org/team`
(danh sách đầy đủ: `--help`).

Sinh repo theo spec mục 2: `cmd/`, `modules/orders`, `web/`, `deploy/`, `api/`, `webkit.yaml`, `README.md`.
`go.mod` require `github.com/hieunyit/webkit v1.1.1`, nhưng gói npm `@hieunyit/webkit-*` **chưa publish**: hiện phải dùng `--webkit-path` trỏ tới checkout này
(sinh `replace` cho Go và dependency `file:` cho npm; chạy `npm run build:libs` trong `web/` của checkout trước).
Chạy lần đầu: làm theo mục "Chạy lần đầu" trong `README.md` của dự án sinh ra (`make env db migrate`, `make admin EMAIL=you@example.com`, `make dev-server`, `make dev-web`).

## Viết module

Vòng lặp hằng ngày (chạy, sinh lại mã, test, gate): [docs/vi/guides/dev-loop.md](docs/vi/guides/dev-loop.md). Đọc [docs/vi/guides/module-authoring.md](docs/vi/guides/module-authoring.md) (hợp đồng, pagination, `module.Write`,
validate, crud, import, service, OpenAPI, frontend) và [docs/vi/guides/bulk-actions.md](docs/vi/guides/bulk-actions.md).
Để bắt đầu một plugin nghiệp vụ mới từ gốc repo, làm theo [hướng dẫn khởi tạo](docs/vi/guides/module-authoring.md#1-tạo).

```sh
npm ci --prefix tools/webkit-plugin --ignore-scripts
node tools/webkit-plugin/bin/webkit-plugin.mjs new assets --crud
```

CLI tạo `plugins/assets/` và đồng bộ đăng ký. Dùng Inventory để [tra cứu theo chức năng](docs/vi/guides/module-authoring.md#worked-example-inventory). Module Go thuần nhỏ nhất là [examples/hello](examples/hello/hello.go).

```go
// plugins/inventory/backend/module.go (rút gọn)
type InventoryModule struct {
	module.Base
	deps module.Deps
}

func Module() module.Module                  { return &InventoryModule{} }       // app.Use(...) trong test
func New() module.Plugin                     { return &InventoryModule{} }       // plugins_gen.go: app.UsePlugin(New())
func (*InventoryModule) Manifest() []byte    { return inventory.Manifest }       // plugin.yaml (go:embed)
func (*InventoryModule) Name() string        { return "inventory" }           // = tên schema Postgres = id plugin
func (*InventoryModule) OpenAPI() []byte     { return inventory.OpenAPISpec }    // gộp vào /api/docs (x-plugin)
func (*InventoryModule) Migrations() fs.FS   { sub, _ := fs.Sub(migrationFS, "migrations"); return sub }

func (*InventoryModule) Permissions() []module.Permission {
	return []module.Permission{
		module.Perm("resource:read", "Xem tài nguyên", "Read resources", module.RoleOwner, module.RoleEditor, module.RoleViewer),
		module.Perm("resource:write", "Tạo và sửa tài nguyên", "Create and update resources", module.RoleOwner, module.RoleEditor),
	}
}
```

```go
// cmd/server/main.go: module thường thì app.Use(mod); plugin do `make plugin-sync` sinh vào plugins_gen.go
app := webkit.New(webkit.MustLoadConfig())
registerPlugins(app) // app.UsePlugin(inventorybackend.New())
app.Run()
```

Trong handler: danh sách dùng `pagination.ServeList`, ghi dùng `module.Write(ctx, m.deps, fn)` (ghi + audit + event
trong một transaction), PATCH dùng `crud.Apply` với `module.MergePatch()` và `module.RequireIfMatch()`, thao tác hàng
loạt dùng `r.Batch` + `go/platform/batch`. Bảng đối chiếu từng việc với file trong inventory ở mục
"Worked example: inventory" của module-authoring.md.

## Triển khai

- Image: `deploy/Dockerfile` (multi-stage: build SPA bằng Node 24, binary Go tĩnh, runtime distroless non-root).
- Helm chart: `deploy/helm/webkit` (Job migrate hook `pre-install,pre-upgrade` với role DDL riêng, Deployment ≥ 2 replica,
  PDB, NetworkPolicy, Ingress, ServiceMonitor, PrometheusRule, dashboard Grafana, CronJob partitions, tuỳ chọn CronJob kiểm chuỗi audit).

```sh
helm lint deploy/helm/webkit --strict
helm template w deploy/helm/webkit --set secrets.existingSecret=s --set pluginDB.existingSecret=p
helm upgrade --install webkit deploy/helm/webkit -n <ns> -f my-values.yaml
```

Trước khi cài: tạo Secret ứng dụng (`secrets.existingSecret`) và Secret `webkit-migrate-secrets` chứa
`WEBKIT_DB_MIGRATE_URL`. Đang nâng cấp bản đã cài: đọc [hướng dẫn nâng cấp](docs/vi/guides/upgrading.md) trước. Vận hành, rollback, xoay khoá, backup/PITR, cảnh báo: [docs/vi/runbook.md](docs/vi/runbook.md).

## Kiểm thử

| Loại | Lệnh |
|---|---|
| Go unit + tích hợp | `make test`; CI: `go test -p 1 -count=1 -race ./...` với `WEBKIT_TEST_DB` trỏ Postgres |
| Lint Go | `make lint` |
| Web (đủ bộ) | `cd web && npm run verify`: check:api, lint, typecheck, vitest, build, check:api-surface, check:i18n, check:contrast, check:css-vars, check:budget (JS khởi tạo ≤ 152 KB gzip), storybook:build, knip (xem script `verify` trong `web/package.json`) |
| E2E (mock API) | `cd web && npm run test:e2e` (Playwright + axe trên `vite preview`) |
| E2E thật | `cd web && WEBKIT_DB_URL=postgres://webkit:webkit@localhost:5432/webkit_e2e?sslmode=disable npm run test:e2e:real` (trình duyệt → Go → Postgres, không mock; DB phải rỗng, `E2E_RECREATE_DB=1` để tạo lại) |
| a11y Storybook | `cd web && npm run storybook:build && npm run test:storybook-a11y` |
| Contract / fuzz | `TOKEN=<admin token> tools/contract/schemathesis.sh` (schemathesis 4.4.1 trong Docker, chạy vào server đang chạy) |
| Hiệu năng (k6) | `tools/perf/setup.sh` rồi `tools/perf/run.sh [label]`; soak: `tools/perf/soak.sh`; kết quả trong [docs/PERF.md](docs/PERF.md) |
| create-webkit-app | `node --test tools/create-webkit-app/test.mjs` |

CI (`.github/workflows/ci.yml`) chạy thêm: Spectral lint OpenAPI, oasdiff phát hiện breaking change, helm lint +
kubeconform, actionlint, gitleaks, govulncheck, gosec, OSV-Scanner, npm audit, go-licenses, Trivy, SBOM, cosign.

## Bảo mật

- Kết quả review bảo mật và trạng thái từng phát hiện: [docs/SECURITY-REVIEW.md](docs/SECURITY-REVIEW.md).
- Các quyết định thiết kế và đánh đổi (kể cả thay đổi phá vỡ API): [docs/DECISIONS.md](docs/DECISIONS.md).
- Production (`app.deploy_env=production`, mặc định) bắt buộc `sslmode=verify-full`, SMTP STARTTLS và `WEBKIT_KEYS_PAGE_TOKEN`;
  khoá bí mật trong `webkit.yaml` làm app từ chối khởi động. Ở mọi môi trường, `WEBKIT_KEYS_PAGE_TOKEN` ngắn hơn 32 byte
  cũng làm app từ chối khởi động (`config.strict`; ở production thì kể cả khi tắt `config.strict`).
- Báo lỗ hổng trong framework: theo [SECURITY.vi.md](SECURITY.vi.md) (báo cáo riêng tư trên GitHub, không mở issue công khai).
  `/.well-known/security.txt` do server phục vụ là đầu mối của đơn vị vận hành một bản triển khai.

## Bố cục repo

```
api/                 OpenAPI lõi (core.openapi.yaml) + luật Spectral
cmd/server/          binary tham chiếu: lõi + plugin (plugins_gen.go do `make plugin-sync` sinh)
go/                  khung Go: module/, webkit/, platform/, testkit/, api/coreapi/ (public); internal/ (lõi, migrations, platform nội bộ)
plugins/             inventory (plugin mẫu đầy đủ); _evil, _e2edep: fixture test/e2e, không vào bản build
examples/            hello (module nhỏ nhất)
web/                 npm workspaces: packages/webkit-{core,ui,app,testkit}, apps/demo, e2e/, scripts/, .changeset/
deploy/              Dockerfile, helm/webkit, webkit.image.yaml
tools/               create-webkit-app, contract (schemathesis), perf (k6), vendor-redoc.sh
docs/                en/ và vi/ (cùng bộ trang), ai/ (cho agent), hồ sơ quyết định và nội bộ
webkit.yaml          cấu hình demo (không chứa bí mật)
docker-compose.yml   Postgres 16 + Redis + Mailpit cho dev
Makefile             build/test/lint/gen-api qua Docker
```

## Tài liệu

[Mục lục tài liệu tiếng Việt](docs/vi/README.md) liệt kê mọi trang. Hay dùng nhất:

- [Chạy lần đầu](docs/vi/getting-started.md), [vòng lặp phát triển](docs/vi/guides/dev-loop.md), [xử lý sự cố](docs/vi/guides/troubleshooting.md)
- [Viết module](docs/vi/guides/module-authoring.md), [viết plugin](docs/vi/guides/plugins.md), [API công khai](docs/vi/guides/public-api.md), [quy ước](docs/vi/CONVENTIONS.md)
- [Kiến trúc](docs/vi/ARCHITECTURE.md), [cấu hình](docs/vi/reference/config.md), [tương thích và phiên bản](docs/vi/COMPATIBILITY.md)
- [Runbook](docs/vi/runbook.md), [nâng cấp](docs/vi/guides/upgrading.md)
- [Đóng góp](CONTRIBUTING.vi.md), [báo lỗ hổng](SECURITY.vi.md), [CHANGELOG](CHANGELOG.md) (tiếng Anh)
- Cho coding agent: [INDEX](docs/ai/INDEX.md) và [Context CLI, Developer MCP](docs/ai/DEVELOPER-MCP.md)

## Giấy phép

Phát hành theo giấy phép [MIT](LICENSE).
