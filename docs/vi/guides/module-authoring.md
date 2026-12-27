# Viết module nghiệp vụ

Hướng dẫn này dành cho người viết module (`go/module`), đi theo thứ tự công việc (lệnh chạy và kiểm hằng ngày: [vòng lặp dev](dev-loop.md)): [tạo](#1-tạo), [khai báo](#2-khai-báo), [migrate](#3-migrate), [test](#4-test), [ship](#5-ship). Sau đó là phần [tra theo việc](#tra-theo-việc) cho từng API. Mọi API ở đó đều opt-in: module cũ vẫn chạy như trước.

## 1. Tạo

Chọn giữa module thường và plugin theo [bảng quyết định](module-vs-plugin.md). Nghiệp vụ mới nên là **plugin**: backend và frontend nằm chung trong `plugins/<id>/`, có manifest khai quyền. Code module không đổi khi đóng gói thành plugin; phần riêng của plugin (manifest, năng lực, cách ly, vòng đời) ở [plugins.md](../../en/guides/plugins.md).

```sh
npm ci --prefix tools/webkit-plugin --ignore-scripts             # một lần: dependency của CLI plugin
node tools/webkit-plugin/bin/webkit-plugin.mjs new <id> --crud   # sinh plugins/<id> và chạy sync
go mod tidy                                                      # thêm dependency Go của plugin vào go.mod
(cd web && npm install)                                          # thêm workspace của plugin vào web/package-lock.json
```

CLI in các bước này ở dòng `next:`. Bỏ qua `go mod tidy` thì `go build` có thể lỗi vì thiếu module; bỏ qua `npm install` thì `doctor` báo `WEBKIT-GEN-001`. Các tuỳ chọn khác (`--profile`, `add capability`, `doctor`, `preflight`) ở [plugins.md](../../en/guides/plugins.md#phát-triển-plugin-với-cli).

Module Go thường (không đóng gói thành plugin) là một kiểu cài `module.Module`, được gắn vào app bằng `Use`:

```go
func main() { webkit.New(webkit.MustLoadConfig()).Use(hello.Module()).Run() }
```

Ví dụ nhỏ nhất (một quyền, một route, không DB) ở [examples/hello](../../../examples/hello/hello.go). Sau khi thêm import mới, chạy `go mod tidy`.

### Bề mặt API được phép import

Module chỉ import các gói public liệt kê trong bảng ở [public-api.md](public-api.md) (gồm cả `go/platform/{dataset,twophase,upload}` và `go/module/moduletest`; mỗi gói có tầng ổn định). Mọi thứ khác nằm trong `go/internal/...` và trình biên dịch Go chặn import từ ngoài `go/`. Hai thay thế thường gặp:

- `system.OpenAPIProvider` → `module.OpenAPIProvider` (cùng một interface, xem [OpenAPI](#openapi-của-module-trong-apidocs)).
- Test cần ghi audit thật mà không cài cả lõi: `webkit.New(cfg).UseCore(testkit.AuditCore()).Use(mod)` (thay cho `audit.New()`).

### Worked example: inventory

`plugins/inventory` là plugin mẫu dùng các API trong tài liệu này (Go ở `backend/`, giao diện ở `frontend/`). Nên chép từ đây khi viết
module hoặc plugin mới. Code module không đổi khi đóng gói thành plugin; phần riêng của plugin (manifest, năng lực, cách
ly, vòng đời) ở [plugins.md](../../en/guides/plugins.md).

| Việc | Cách làm trong inventory | File |
|---|---|---|
| Danh sách | `pagination.ServeList(w, r, m.deps.Pages, listSchema, ListSource{Prepare: AndScope, Fetch, Count, Expand: {"owner_user": m.expandOwners}})`; sort key đọc từ `db` tag | handlers.go |
| Kiểm tra body | struct `resourceInput` với tag `validate`/`code`/`msg`; create, patch, archive và import dùng chung | handlers.go, ext.go |
| Đọc row động | `SELECT r.* ...` + `pgx.CollectRows(rows, pgx.RowToStructByName[store.InventoryResource])` (sqlc.yaml bật `emit_db_tags`) | store.go |
| Kiểu API | `Resource` nhúng row sqlc; json tag và field ẩn (`version` → `json:"-"`) khai bằng `go_struct_tag` trong sqlc.yaml | store.go, sqlc.yaml |
| Tạo có scope | `module.ScopeFromBody("scope_id", "inventory", "customer")`, không tự đọc lại `r.Body` | module.go |
| Tiền điều kiện | `module.MergePatch()` (415) và `module.RequireIfMatch()` (428), chạy sau kiểm quyền | module.go |
| Ghi + audit + event | `module.Write(ctx, m.deps, fn)`; `change(action, res, reason, diff)` dựng `module.Change` (nil khi không có diff) | handlers.go, store.go |
| PATCH / archive | `m.rows().Update(r, tx, id, func(next) { return crud.Apply(next, &patch) })`; archive dry-run dùng `Preview` | handlers.go, store.go |
| Import | `crud.ImportKind(crud.ImportSpec[Resource]{Parse, Find, Merge, Insert, Update})`, khoá tự nhiên là tên đang active | ext.go |
| Metadata | `module.Perm`, `module.Action`, `module.Column` | module.go, ext.go |
| Service | `Provides()` → `inventory.resources` (interface `inventory.Resources`) | module.go, ext.go |
| DSAR | `PersonalData` xuất các tài nguyên user sở hữu; không có `Anonymize` vì chỉ giữ `owner_user_id` | ext.go |
| Cấu hình | `Config{SearchLimit}` đọc bằng `Deps.Config.Decode`, đặt được chỉ qua env `WEBKIT_MODULES_INVENTORY_SEARCH_LIMIT` | module.go |
| API docs | `plugins/inventory/openapi.go`: `//go:embed api/inventory.openapi.yaml`; backend `OpenAPI() []byte { return inventory.OpenAPISpec }` | module.go |
| Người phụ trách | `checkOwner` qua `Deps.Users` (`core_api.users_public`), không FK sang `core.users`; `owner_user` (UserRef có email) qua `core_read: users_contact` | store.go, handlers.go |
| Plugin | `New() module.Plugin` + `Manifest()`; `plugin.yaml` khai năng lực; `cmd/server/plugins_gen.go` đăng ký | module.go, ../plugin.yaml |

Inventory không cài `ScopeProvider`: nó không lưu bảng khách hàng, scope chỉ là UUID. Module có bảng scope thì cài thêm `BatchGet` (xem [ScopeProvider.BatchGet](#scopeproviderbatchget)).

## 2. Khai báo

Nhúng `module.Base` rồi chỉ cài những phương thức cần dùng. `Name()` phải khớp `[a-z][a-z0-9_]{1,30}`: nó đồng thời là tên schema DB, namespace i18n và nhãn log.

| Phương thức | Khai báo gì |
|---|---|
| `Permissions()` | Mã quyền (`resource:write`), mô tả vi/en, vai trò mặc định |
| `Routes(r)` | Route dưới `/api/v1`, mỗi route chọn `module.Require`, `Public` hoặc `Authenticated` |
| `Migrations()` | File goose của schema riêng ([bước 3](#3-migrate)) |
| `Jobs()`, `Events()` | Handler job và subscriber event |
| `AuditActions()` | Action audit và [allowlist trường](#allowlist-các-trường-audit-auditactionwithfields-auditentryfields) |
| `Settings()` | Cài đặt hệ thống của module |
| `Extensions()` | Search, ownership, scope, import/export, dữ liệu cá nhân, dataset... |
| `Init(ctx, deps)` | Nhận `module.Deps` (DB, Tx, Authz, Audit, Users, Jobs, Events...) |

Khai báo metadata ngắn: `module.Perm(code, vi, en, roles...)`, `module.Action(code, vi, en)`, `module.Column(key, vi, en)`. Với plugin, quyền và năng lực còn phải có trong `plugin.yaml`; sửa manifest xong chạy `make plugin-sync`.

Route và spec của module:

### Tiền điều kiện của route: `module.MergePatch()`, `module.RequireIfMatch()`

```go
r.PATCH("/items/{id}", m.patch, module.Require("item:write"), byID, module.MergePatch(), module.RequireIfMatch())
```

- `MergePatch()`: 415 `unsupported_media_type` nếu Content-Type không phải `application/merge-patch+json` (cho phép tham số như `; charset=utf-8`).
- `RequireIfMatch()`: 428 `if_match_required` nếu thiếu header `If-Match`. So sánh với version (412) vẫn do handler làm, xem `crud.Rows`.
- Thứ tự: xác thực → kiểm quyền (401/403) → 415 → 428 → `WithMiddleware` → handler. Request bị từ chối không chạm tới handler.

### Lấy scope từ body: ScopeFromBody

```go
r.POST("/resources", m.create, module.Require("resource:write"), module.ScopeFromBody("scope_id", "inventory", "customer"))
```

- Router đọc body một lần, tối đa 1 MiB; quá giới hạn thì trả 413.
- Quyền được kiểm trên scope `{inventory, customer, body.scope_id}`.
- Nếu field vắng hoặc `null`, quyền được kiểm trên toàn hệ thống. Nếu field không phải UUID thì trả 422.
- Handler nhận lại body nguyên vẹn và đọc lại được. Module không cần tự đọc rồi nạp lại `r.Body`.
- Không dùng chung với `Scoped`.

### Tuỳ chọn route: WithTimeout, Streaming, WithMiddleware, NoReplayStore

Không còn timeout 30s cứng ở chuỗi middleware chung. Deadline giờ được đặt theo từng route:

- **Mặc định:** dùng `server.request_timeout`, mặc định 30s.
- **`module.WithTimeout(d)`:** deadline riêng cho route, đồng thời lùi write deadline của server. Dùng cho export đồng bộ dài.
- **`module.Streaming()`:** dùng cho SSE hoặc tải chunked. Route không có deadline request, không có write deadline, và có header `X-Accel-Buffering: no`.
  - Flush bằng `http.NewResponseController(w).Flush()`.
  - Handler phải thoát khi `r.Context()` kết thúc.
  - Không dùng chung với `WithTimeout`.
- **`module.WithMiddleware(mw...)`:** middleware riêng của route, xếp ngoài cùng trước. Nó chạy sau bước xác thực và kiểm quyền, nên request bị từ chối không bao giờ tới middleware này.
- **`module.NoReplayStore()`:** dùng cho route trả secret dùng một lần (API token, secret TOTP, mã khôi phục, token
  enrollment). Middleware `Idempotency-Key` vẫn giữ key nhưng không lưu phản hồi (header, body) vào
  `core.idempotency_keys`:
  - Request trùng đang chạy: 409 `idempotency_key_in_progress`, như mặc định.
  - Gửi lại cùng key và cùng body sau một phản hồi 2xx: 422 `idempotency_key_reused`. Handler không chạy lại và
    phản hồi cũ không được phát lại. Client đã mất phản hồi đầu thì gửi request mới với key mới, nhận secret mới
    và nên thu hồi secret không nhận được.
  - Sau phản hồi khác 2xx (4xx, 5xx): key được bỏ, gửi lại cùng key thì handler chạy lại.
  - Route không dùng tuỳ chọn này giữ hành vi mặc định (lưu và phát lại). Các route lõi cấp secret đã bật tuỳ chọn.
    Đây là cơ chế duy nhất: middleware không suy đoán theo path, nên route cấp secret không khai tuỳ chọn này sẽ bị lưu phản hồi. Khi đăng ký, route POST có đuôi path như `/tokens`, `/api-tokens`, `/scim-tokens`, `/mfa-factors`, `/recovery-codes:regenerate` mà không khai tuỳ chọn này (cũng không `TransactionalReplay()`) được ghi một dòng `WARN` nêu method, path và module. Route
    `TransactionalReplay()` bỏ hẳn kho idempotency nên không cần tuỳ chọn này.

### Phát hiện route trùng

Lúc khởi động, hai route có cùng method và cùng path đều bị phát hiện, kể cả khi chúng nằm ở hai module khác nhau hoặc tên tham số khác nhau (`/items/{id}` và `/items/{item_id}`). `Build` khi đó trả lỗi nêu tên cả hai module, ví dụ: `duplicate route "GET /api/v1/items/{}" in modules "first" and "second"`.

### OpenAPI của module trong /api/docs

Module cài `module.OpenAPIProvider` (interface tuỳ chọn, `go/module/openapi.go`) để spec của mình được gộp vào tài liệu API:

```go
//go:embed api/inventory.openapi.yaml
var openAPISpec []byte

// OpenAPI đóng góp spec vào /api/docs và /api/openapi.json.
func (m *Module) OpenAPI() []byte { return openAPISpec }
```

- `GET /api/docs` (cần đăng nhập): Redoc 3.2.0 tự host (nhúng gzip trong binary, nạp lại bằng `tools/vendor-redoc.sh`). Trang không có inline script; CSP riêng `system.DocsCSP` chỉ nới `style-src 'unsafe-inline'` cho CSS-in-JS của Redoc. Telemetry của Redoc bị tắt và CSP chặn mọi kết nối ra ngoài.
- `GET /api/openapi.json` (hoặc `/api/docs?format=json`): spec lõi + mọi module, dạng JSON.
- Luật gộp: `$ref` tới `core.openapi.yaml#...` thành ref nội bộ; component của module đổi tên thành `<module>.<Tên>` (vd. `inventory.Resource`), nên hai module cùng có `Item` vẫn không đụng nhau. Path được thêm tiền tố mount: `servers[0].url` của module trừ `/api/v1` (vd. `/api/v1/billing` → `/billing/...`).
- Lỗi khi gộp làm `SetRegistry` trả lỗi, server không khởi động. Các lỗi gồm: path+method trùng với lõi hoặc module khác (tên tham số khác nhau vẫn tính là trùng), `operationId` trùng, `$ref` tới file khác, `$ref` treo, `servers` nằm ngoài `/api/v1`. Dự án dùng webkit kiểm bằng cách khởi động app trên một database tạm: `go run ./cmd/server routes` (lệnh này chạy migration, dựng app và in danh sách route, thoát lỗi khi gộp spec thất bại). Test nội bộ của framework gọi thẳng `system.MergeOpenAPI`, nhưng gói đó nằm trong `go/internal` nên code ngoài repo webkit không import được.

#### Kiểm request theo spec lúc chạy và changelog
- Spec gộp ở trên cũng là spec mà server dùng để kiểm request (`api.validate_requests`: `off` | `log` | `enforce`; mặc định `log` khi `app.deploy_env=production`, `enforce` ở môi trường khác và trong test). Bước kiểm nằm sau kiểm quyền, trước `WithMiddleware` và handler. Module không phải viết gì thêm: route nào có operation trùng METHOD + path trong spec thì được kiểm.
- Được kiểm: body JSON (`application/json`, `*+json`), tham số query và path. Không kiểm: header/cookie (If-Match, Idempotency-Key giữ 428/400 của handler), body multipart và các body không phải JSON, route `Streaming()`, SCIM, body của `r.Batch` (gói `batch` tự kiểm và trả `batch_too_large`/428). `format` (uuid, email...) không được kiểm ở bước này; handler vẫn parse id như cũ.
- Vi phạm là 422 `validation_failed` với mỗi lỗi một mục: `pointer` (JSON pointer, vd. `/labels/Bad`) hoặc `parameter`, `code` (`required`, `too_long`, `not_in_enum`, `unknown_field`...). Content-Type sai, JSON hỏng, body quá lớn, thiếu body vẫn do handler trả (415/400/413). Route không có trong spec không bị chặn, nên spec thiếu operation thì không có lớp kiểm này: giữ spec đầy đủ.
- Hệ quả khi viết spec: spec phải đúng với handler, nếu không request hợp lệ sẽ bị 422 ở dev/test. Thông điệp lỗi từ bước này là chung (vd. "Giá trị phải là một trong: server, database, cluster"); thông điệp riêng của handler chỉ còn với lỗi spec không diễn tả được.
- Changelog: thêm `info.x-changelog` (mới nhất trước, `{version, date, changes[]}`, mục đầu khớp `info.version`; Spectral `wk-changelog` bắt buộc). `/api/docs` hiển thị mục "Changelog" gồm changelog lõi và của từng module.
- Zod cho form: `npm run gen:api` sinh `api/schema.zod.ts` cạnh `schema.d.ts` (mỗi component một export `XSchema`, `XInputSchema` bỏ trường readOnly, `<OperationId>BodySchema` cho body inline). Form dùng `.pick/.extend/.refine` trên schema sinh thay vì viết tay.

## 3. Migrate

`Migrations()` trả một `fs.FS` có các file goose `*.sql` (`-- +goose Up` / `-- +goose Down`) ngay ở gốc:

```go
//go:embed migrations/*.sql
var migrationFS embed.FS

func (*Module) Migrations() fs.FS {
	sub, _ := fs.Sub(migrationFS, "migrations") // không lỗi được: thư mục đã được nhúng
	return sub
}
```

- Chỉ động vào schema trùng `Name()`. App tạo schema trước khi migrate; bảng version là `<schema>.goose_db_version`.
- Tên file `YYYYMMDDHHMM_mo_ta.sql`. Không sửa migration đã phát hành: thêm file mới có timestamp lớn hơn file cuối.
- Ưu tiên thay đổi chỉ mở rộng (expand-only), để rollback image vẫn chạy được trên schema mới ([runbook 2.0b](../runbook.md#20b-nâng-cấp-rollback-và-nhiều-replica)).
- App tự migrate khi khởi động nếu `migrate.on_start` bật; production thường tắt và chạy lệnh `migrate` bằng Job riêng.
- Plugin `isolated` chạy migration bằng role DB riêng và bị kiểm SQL: xem [plugin-security-rules.md](../../en/guides/plugin-security-rules.md) và [plugin-isolation.md](../../en/guides/plugin-isolation.md).

Quy ước cột và kiểu dữ liệu: [ARCHITECTURE.md](../ARCHITECTURE.md#migration-file-và-dải-số). Ví dụ: `plugins/inventory/backend/migrations/`.

## 4. Test

- **Không cần DB:** `testkit.New(t, testkit.Allow("greeting:read"), hello.Module())` dựng app với quyền giả. Chỉ dùng cho những đường đi không truy vấn DB, ví dụ kiểm 401/403. Mẫu: [examples/hello/hello_test.go](../../../examples/hello/hello_test.go).
- **Plugin, không cần DB:** `go/module/moduletest` giả lập Directory, capability, dataset, workspace... ([plugins.md](../../en/guides/plugins.md#unit-tests-without-a-database-gomodulemoduletest)).
- **Có DB:** đặt `WEBKIT_TEST_DB` trỏ tới một DB test riêng, xoá được. `testkit.NewWithDB` dựng app trên DB đó; `testkit.NewWithDBContract` còn đối chiếu với spec OpenAPI. Thiếu biến này test sẽ skip (`go test -v` để thấy). Nhiều package dùng chung một DB thì chạy `go test -p 1`.
- **Quyền:** thử cả trường hợp bị từ chối, và một ID hợp lệ thuộc scope khác.
- **Trước khi commit (plugin):** `webkit-plugin preflight <id>`; khi đang sửa thì thêm `--fast`.

Lệnh theo phạm vi thay đổi: [docs/ai/TASKS.md](../../ai/TASKS.md).

## 5. Ship

1. Sinh lại file và kiểm: `make plugin-sync`, `make plugin-check` (plugin). Đừng sửa tay file sinh.
2. Plugin xin thêm quyền thì phải được duyệt: review `plugins.capabilities.json`, và admin duyệt lại sau khi deploy ([plugins.md](../../en/guides/plugins.md#isolation-levels-tiers-and-approval)).
3. Deploy: chạy `migrate` trước khi binary mới phục vụ ([plugins.md](../../en/guides/plugins.md#deploying), [upgrading.md](upgrading.md)).
4. Bật plugin: skeleton đặt `default_enabled: false`, nên sau lần deploy đầu plugin ở trạng thái tắt (menu ẩn, route trả 404 `plugin_disabled`). Super admin bật nó trong System › Plugin. Plugin đang `pending_approval` thì duyệt trước ([plugins.md](../../en/guides/plugins.md#isolation-levels-tiers-and-approval)). Muốn bật ngay từ lần cài đầu thì đặt `default_enabled: true` trước khi deploy.

## Tra theo việc

| Cần | Mục |
|---|---|
| Danh sách, phân trang, lọc theo phạm vi | [Danh sách](#danh-sách-và-truy-vấn) |
| Ghi dữ liệu, validate, audit, import, hàng loạt | [Ghi dữ liệu](#ghi-dữ-liệu-và-audit) |
| Service giữa module, scope, cấu hình, dữ liệu cá nhân, dataset | [Tích hợp](#tích-hợp-với-lõi) |
| Job, event, tắt máy | [Việc chạy nền](#việc-chạy-nền) |
| File, upload, thao tác nhiều bước | [Lưu trữ](#lưu-trữ-file-depsstorage) |
| Giao diện | [Frontend](#frontend) |

## Danh sách và truy vấn

### Danh sách có phân trang: `Deps.Pages` và `pagination.ServeList`

Trong `Init`, mỗi module nhận `Deps.Pages` (kiểu `module.PageCodec`). Codec này ký page token bằng khoá `WEBKIT_KEYS_PAGE_TOKEN`, tách riêng theo tên module. Nhờ vậy module không còn phải tự mã hoá cursor.

Một handler danh sách chỉ cần khai báo một `query.Schema` (allowlist các cột lọc và sắp xếp) và một `pagination.ListSource`:

```go
var schema = query.Schema{
	Fields:      map[string]query.FieldSpec{"status": {Column: "r.status", Kind: query.KindString}},
	SortFields:  map[string]string{"name": "r.name", "created_at": "r.created_at", "id": "r.id"},
	DefaultSort: []query.SortTerm{{Field: "created_at", Column: "r.created_at", Desc: true}},
	IDColumn:    "r.id",
}

func (m *Mod) list(w http.ResponseWriter, r *http.Request) {
	pagination.ServeList(w, r, m.deps.Pages, schema, pagination.ListSource[Item]{
		Prepare: func(ctx context.Context, l *pagination.List) error {
			set, err := m.deps.Authz.ScopeFilter(ctx, "item:read", "customer")
			l.AndScope(set, "r.scope_id") // hoặc l.And(cond, args...) với placeholder bắt đầu từ l.NextArg()
			return err
		},
		Fetch: m.fetch, // SELECT ... WHERE where ORDER BY orderBy LIMIT limit
		Count: m.count, // tuỳ chọn, dùng khi include_total=true
		Key:   func(it Item, f string) any { /* trả giá trị cột sort f: time.Time, uuid, string */ },
	})
}
```

- `ParseList` đọc các tham số `page_size`, `page_token`, `include_total`, `order_by`, `fields`, `expand` và các bộ lọc trong schema.
- Token bị sửa, hoặc token dùng lại với bộ lọc hay `order_by` khác, đều trả 400.
- Cột sort phải là NOT NULL. Cột id đóng vai trò tie-breaker.
- Muốn tự điều khiển từng bước thì dùng `ParseList`, `l.Where()`, `l.CountWhere()` và `ListPage`.

### Danh sách: `ListSource.Expand` và sort key tự đọc từ tag

```go
pagination.ServeList(w, r, m.deps.Pages, schema, pagination.ListSource[Item]{
	Prepare: ..., Fetch: m.fetch, Count: m.count, // Key bỏ trống
	Expand:  map[string]func(context.Context, []Item) error{"owner_user": m.expandOwners},
})
```

- `Expand`: giá trị `?expand=` không có trong map bị trả 400 `invalid_request` trước khi truy vấn. Hook của mỗi giá trị được gọi một lần trên trang kết quả; hook lỗi thì request lỗi. Map nil giữ hành vi cũ.
- `Key` nil: sort key đọc bằng reflection từ field có tag `db` (rồi tới `json`) bằng tên cột bỏ alias (`r.created_at` → `created_at`), tìm cả trong struct nhúng. Cột không có field thì trả 500 trước khi truy vấn, không ra cursor hỏng. Dùng trực tiếp: `pagination.RowKey[T](sorts)`.

### Đếm dòng bị ẩn do phạm vi: `hidden_count`

Danh sách lọc theo phạm vi quyền phải cho biết có bao nhiêu dòng khớp bộ lọc nhưng nằm ngoài phạm vi, và chỉ trả con số đó. Không bao giờ trả id hay nội dung của dòng bị ẩn.

- Điều kiện phạm vi thêm bằng `l.AndScope(set, col)` hoặc `l.AndScopeCond(cond, args...)` (ví dụ `provider.Condition(col, ids, l.NextArg())`). Đừng dùng `l.And` cho điều kiện phạm vi, vì `And` coi đó là bộ lọc của người gọi.
- Client gửi `include_hidden_count=true`. Khi đó `RunList`/`ServeList` gọi lại `ListSource.Count` với `l.HiddenWhere()`: mọi điều kiện không phải phạm vi, `AND NOT COALESCE(<điều kiện phạm vi>, FALSE)`. Kết quả đặt vào `Page.HiddenCount` (`hidden_count`). Module không phải viết thêm gì.
- Chỉ tính khi được yêu cầu, vì tốn thêm một câu đếm. `ScopeSet.All` (super admin, quyền toàn hệ thống) trả 0 mà không truy vấn. Người gọi không có phạm vi nào (`ScopeSet` rỗng) thì không nhận trường này, để không lộ con số cho người không có quyền trên tập hợp.
- Handler tự viết SQL: dùng `l.HiddenWhere()` trực tiếp. `where == ""` nghĩa là 0; `ok == false` nghĩa là bỏ trường.
- OpenAPI: thêm `$ref: core.openapi.yaml#/components/parameters/IncludeHiddenCount` vào GET danh sách. `hidden_count` đã có trong schema `Page`.
- Web: `<ListPage hiddenCount={data?.hidden_count} />` hoặc `<HiddenCountNote count={...} />` hiện "N mục bị ẩn do giới hạn phạm vi quyền".

## Ghi dữ liệu và audit

### Ghi + audit + event trong một tx: `module.Write`

```go
res, err := module.Write(ctx, m.deps, func(tx pgx.Tx) (Item, *module.Change, error) {
	it, err := m.q.WithTx(tx).InsertItem(ctx, p)
	return it, &module.Change{
		Audit: module.AuditEntry{Action: "item.create", TargetType: "item", TargetID: it.ID, Changes: diff},
		Event: "billing.item.created", Data: map[string]any{"id": it.ID},
	}, err
})
```

- `fn` chạy trong `Deps.Tx`; nếu `Tx` nil thì mở transaction trên `Deps.DB`.
- `Change` trả về được ghi audit (`Audit.InTx`) và publish event (`Events.Publish`) **trong cùng tx**.
- Lỗi ở bất kỳ bước nào (fn, audit, publish) đều rollback toàn bộ; `Write` trả zero T kèm lỗi.
- `Change` nil: commit không audit. Dùng cho PATCH không đổi gì hoặc dry-run.
- Có `Change` mà `Deps.Audit` nil thì trả `module.ErrNoAudit`: không bao giờ commit một thao tác ghi thiếu audit. `Deps.Events` nil thì chỉ bỏ event (test đơn vị).
- Đang ở trong tx có sẵn (`CommitRow`, `Transfer`) thì gọi `m.deps.Record(ctx, tx, change)`.

### Validator khai báo: `platform/validate`

Không thêm dependency. Khai rule bằng tag trên struct request:

```go
type createBody struct {
	Name   string            `json:"name" validate:"trim,runes=1..120" code:"invalid_format" msg:"Tên phải từ 1-120 ký tự"`
	Kind   string            `json:"kind" validate:"oneof=server|database|cluster"`
	Note   *string           `json:"note" validate:"trim,runes=..500"`
	Labels map[string]string `json:"labels" validate:"labels"`
}
if err := validate.Decode(r, &body); err != nil { httpx.Fail(w, r, err); return } // hoặc validate.DecodeMergePatch
```

| Rule | Ý nghĩa | Mã lỗi mặc định |
|---|---|---|
| `trim` | `strings.TrimSpace` tại chỗ (string, *string) | — |
| `required` | string khác rỗng sau trim; pointer/map/slice khác nil | `required` |
| `runes=MIN..MAX` | độ dài theo ký tự, bỏ trống một đầu được | `too_short` / `too_long` |
| `oneof=a\|b` | giá trị thuộc danh sách | `not_in_enum` |
| `labels` | như `httpx.ValidateLabels`; map[string]*string bỏ qua giá trị null (merge patch xoá nhãn) | theo từng khoá |

- Pointer nil (field vắng trong PATCH) bỏ qua mọi rule trừ `required`.
- Tag `code` và `msg` thay mã và thông điệp của field (trừ `labels`).
- Lỗi trả đúng định dạng 422 `validation_failed` hiện có, pointer là `/<json name>`.
- Cần thêm kiểm tra riêng (theo actor, theo DB) thì dùng `validate.Fields(&body)`, nối thêm `FieldError` rồi trả `apierr.Validation(errs...)`.
- Import dùng lại cùng struct: `validate.Columns(validate.Fields(&in))` cho ra map lỗi theo cột.
- Tag sai là lỗi lập trình: `Fields` panic (recoverer trả 500), nên mỗi route cần ít nhất một test.

### PATCH có khoá dòng, If-Match và diff tự động: `platform/crud`

```go
rows := crud.Rows[Item]{
	Lock:    func(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Item, error) { /* SELECT ... FOR UPDATE; db.NotFound */ },
	Store:   func(ctx context.Context, tx pgx.Tx, next Item) (Item, error) { /* UPDATE ... version+1 WHERE version=$n; 412 khi trượt */ },
	Version: func(it Item) int64 { return it.Version },
}
var patch struct { // allowlist các field được sửa
	Name   *string            `json:"name" validate:"trim,runes=1..120"`
	Labels map[string]*string `json:"labels" validate:"labels"`
}
// trong module.Write:
res, diff, err := rows.Update(r, tx, id, func(next *Item) error { return crud.Apply(next, &patch) })
return res, changeOrNil(diff), err
```

- `Rows.Update`: khoá dòng, kiểm `If-Match` với version (428 thiếu, 412 lệch, 404 không có), cho `edit` sửa một bản sao, rồi chỉ `Store` khi `crud.Diff` khác rỗng. `diff == nil` nghĩa là không đổi gì: không ghi, không tăng version, không audit.
- `Rows.Preview`: cùng các kiểm tra và `edit` nhưng không ghi (dry-run). `Rows.Apply`: như Update nhưng không có request (import, job), version vẫn được kiểm ở `Store`.
- `crud.Apply(dst, patch)`: chép field `*V` khác nil sang field cùng tên JSON; `map[string]*V` gộp vào bản sao của map (null là xoá). Patch có field mà row không có, hoặc sai kiểu, thì trả lỗi. JSON null không xoá được field qua `*V`; field nullable cần tự xử lý.
- `crud.Diff(before, after, fields...)` trả `{"before": {...}, "after": {...}}` theo tên JSON. Field `json:"-"` (version, secret) không bao giờ vào audit.
- `edit` phải thay map/slice thay vì sửa tại chỗ (`Apply` đã làm vậy), nếu không diff sẽ không thấy thay đổi.

### Import theo khoá tự nhiên: `crud.ImportKind`

`crud.ImportKind(crud.ImportSpec[T]{...})` trả về một `module.ImportKindV2` (`create_only`, `upsert`). Module khai:

- `Parse`: CSV row thành record, kèm lỗi theo cột;
- `Find`: tìm record hiện có theo khoá (tx nil lúc preview, tx commit lúc commit);
- `Merge`: gộp record mới vào record cũ, hoặc trả lỗi (khác scope, field bất biến);
- `Insert`, `Update`: ghi kèm audit bằng `Deps.Record`. `Update` nhận diff.

Adapter quyết định `create` / `update` / `unchanged` (diff rỗng), báo `KeyColumn` = `ExistsMessage` khi trùng khoá ở `create_only`, plan lại từng dòng trong tx commit, và cài `ValidateRow`/`CommitRow` cũ như `create_only`.

### ImportKindV2: mode, scope, params

Nếu ImportKind cài thêm `module.ImportKindV2`, nó nhận được `module.ImportRequest{Mode, Scope, Params}`.

- Các phương thức cần cài: `Modes()`, `ValidateRowV2` và `CommitRowV2`.
- `ValidateRowV2` trả `ImportRowPlan{Errors, Action}`, với Action là `create`, `update` hoặc `unchanged`. Bản preview đếm theo đúng Action này. Dòng `unchanged` không được commit.
- Mode không có trong `Modes()` bị từ chối ngay ở `POST /imports` (422).
- Kind cũ, chỉ có `ValidateRow` và `CommitRow`, vẫn chạy như trước và chấp nhận mọi mode.

### Thao tác hàng loạt: `r.Batch` + `platform/batch`

`POST /<collection>:batch<Action>` với body `{ids: [...]}` hoặc `{filter: {...}}`, tối đa 200 mục. Viết hàm làm trên
MỘT đối tượng trong tx (tách từ handler đơn lẻ để hai nơi dùng chung), rồi:

```go
r.Batch("/resources:batchDelete", batch.Handler(batch.Spec[batch.None]{
	Deps:       func() module.Deps { return m.deps },
	Permission: "resource:archive",           // kiểm trên scope của TỪNG đối tượng
	Scope:      m.batchScopes,                // ids -> scope, một query
	Filter:     m.batchFilter("resource:archive"), // tuỳ chọn: "chọn tất cả N kết quả"
	Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ *batch.None) (*module.Change, error) {
		return m.deleteIn(ctx, tx, id)
	},
}), module.Require("resource:archive"), module.AnyScope(scopeKind))
```

`Mode: batch.PerItem` cho action mà từng mục độc lập; email/việc ngoài DB đặt trong `batch.AfterCommit`. Chi tiết,
hợp đồng HTTP và OpenAPI mẫu: [bulk-actions.md](bulk-actions.md). Ví dụ đầy đủ: `plugins/inventory/backend/batch.go`.

### Allowlist các trường audit: `AuditAction.WithFields`, `AuditEntry.Fields`

Khai báo những khoá của `AuditEntry.Changes` mà action được ghi vào audit. Khoá nằm ngoài danh sách sẽ bị bỏ.

```go
func (*Module) AuditActions() []module.AuditAction {
	return []module.AuditAction{
		module.Action("item.update", "Sửa item", "Update item").WithFields("name", "status", "labels"),
	}
}
```

- Diff dạng `{"before": {...}, "after": {...}}` (do `crud.Diff` tạo) vẫn dùng được: allowlist lọc khoá bên trong before/after.
- `AuditEntry.Fields` đè allowlist của action cho riêng một entry. `WithFields()` không tham số nghĩa là không ghi `changes` nào.
- Denylist (`password`, `token`, `secret`, `api_key`, ...) vẫn áp ở mọi cấp, kể cả với trường đã cho phép.
- Action không khai báo allowlist thì dùng mặc định tương thích ngược: giữ giá trị vô hướng, danh sách giá trị vô hướng và cặp before/after của chúng. Object lồng tự do bị bỏ, và log cảnh báo một lần cho mỗi action.
- Allowlist của các action lõi nằm ở `go/internal/core/audit/redact.go` (`coreAuditFields`).
- Plugin: `changes` của một entry tối đa 1 MiB (1048576 byte, đo trên dạng text của `jsonb`, cố định). Lớn hơn thì `core_api.audit_append` từ chối với SQLSTATE `22023` và cả transaction của plugin rollback. Ghi id, trường đã đổi và tóm tắt ngắn, không ghi nguyên tài liệu hay danh sách lớn.

### Thao tác ghi bị handler từ chối được audit tự động

Module không cần tự ghi audit khi từ chối một thao tác ghi. Handler chỉ cần trả `apierr.PermissionDenied(perm)` (hoặc `module.ErrPermissionDenied`, `self_action_forbidden`) qua `httpx.Fail`.

Thông điệp lỗi:
- `title`, `detail`, `message` viết bằng tiếng Anh, ngắn gọn. UI dịch theo `code` cùng `pointer`/`parameter`.
- Không đưa `err.Error()` vào thông điệp; dùng `.WithCause(err)`.
- Lỗi tham số query dùng `apierr.Param`; lỗi ở gốc body dùng `apierr.Field("", …)`.
- `required_permission` chỉ chứa mã permission. Thao tác đòi một vai trò thì trả `apierr.RoleRequired("super_admin")` (trường `required_role`).
- Phiên bản cũ luôn là `etag_mismatch`.

Router sẽ ghi `authz.permission_denied` một lần, sau khi handler trả về và trong transaction riêng. Entry có actor, `route`, `permission`, và target lấy từ `{x_id}` cuối cùng trong path. Lần đọc bị từ chối thì không ghi audit.

Thao tác hàng loạt (`platform/batch`) cũng được audit theo cách này, cho từng đối tượng bị từ chối, kèm `batch_id`. Xem [bulk-actions.md](bulk-actions.md).

### Allowlist khoá log ở production

Ở production, logger của app (`Deps.Log`) chỉ in giá trị của các khoá thuộc tính nằm trong allowlist. Khoá ngoài allowlist vẫn được in nhưng giá trị bị đổi thành `"[FILTERED]"`. Allowlist mặc định gồm các khoá của framework (`request_id`, `err`, `user_id`, `module`, `id`, `name`, `count`... xem `wklog.DefaultAllowedKeys()`). Module log khoá riêng thì người vận hành khai thêm:

```yaml
observability:
  log_allowlist_extra: [sku, warehouse]   # hoặc env WEBKIT_OBSERVABILITY_LOG_ALLOWLIST_EXTRA=sku,warehouse
```

- Nên dùng lại khoá chung (`id`, `name`, `count`, `err`) thay vì đặt khoá mới.
- Không log dữ liệu cá nhân (email, tên) dưới khoá đã cho phép.
- Denylist (`password`, `token`, `secret`...) luôn áp, kể cả ngoài production.

## Tích hợp với lõi

### Gọi đồng bộ giữa các module: service registry

Module cung cấp service cài `module.ServiceExporter`:

```go
func (m *Billing) Provides() []module.ServiceDef {
	return []module.ServiceDef{module.ProvideService[billing.Invoices]("billing.invoices", func() billing.Invoices { return m.svc })}
}
```

Module dùng service cài `module.ServiceConsumer`, rồi lấy service ra bằng `module.MustService` hoặc `module.GetService`:

```go
func (m *CRM) Requires() []string { return []string{"billing.invoices"} }
inv := module.MustService[billing.Invoices](m.deps.Services, "billing.invoices")
```

Ứng dụng từ chối khởi động, kèm thông báo lỗi rõ ràng, trong các trường hợp sau:

- tên service bị trùng: lỗi nêu cả hai module;
- thiếu provider cho một service được `Requires`;
- vòng phụ thuộc giữa các module (`aa -> bb -> cc -> aa`);
- service trả về nil hoặc sai kiểu.

Service chỉ được resolve sau khi mọi `Init` đã chạy xong, vì vậy phải tra cứu trong handler, job hoặc Runner. Nếu gọi trong `Init`, `GetService` trả `ErrServicesNotReady`.

### ScopeProvider.BatchGet

Nếu ScopeProvider của module cài thêm `module.ScopeBatchGetter`, thì `BatchGet(ctx, ids)` trả về `map[id]*ScopeInfo` sau một truy vấn.

- RBAC dùng nó khi đặt tên scope cho một trang role binding và cho danh sách quyền hiệu lực. Mỗi loại scope chỉ tốn một lời gọi, thay vì một `Get` cho mỗi binding (N+1).
- Không cài thì framework tự gọi `Get` cho từng id khác nhau, qua `module.GetScopes`.

### Cấu hình module chỉ khai trong env

`Deps.Config.Decode(&cfg)` lấy key theo hai nguồn: các key có trong YAML, và các json tag của struct đích. Vì vậy một key chỉ đặt trong env, ví dụ `WEBKIT_MODULES_BILLING_GATEWAY_URL`, vẫn được đọc mà không cần placeholder trong `webkit.yaml`.

- Chuỗi trong env được chuyển sang kiểu của field: số, bool, `time.Duration` (`"45s"`), `[]string` (`"a,b"` hoặc mảng JSON), hoặc giá trị JSON bất kỳ.
- Struct lồng nhau ánh xạ sang key có dấu chấm.
- Key YAML không có trong struct vẫn bị báo lỗi (strict).
- `Section.Keys()` liệt kê các key đang có trong YAML.

### Dữ liệu cá nhân: PersonalDataProvider và AnonymizeProvider

Hai provider này khai trong `Extensions`:

```go
module.Extensions{PersonalData: []module.PersonalDataProvider{p}, Anonymize: []module.AnonymizeProvider{p}}
```

- `ExportPersonalData(ctx, userID)` cung cấp dữ liệu cho `GET /me/personal-data` (DSAR). Kết quả nằm ở `modules.<module>.<Kind()>`. Provider nào lỗi thì mục của nó ghi `{"error":"unavailable"}`, phần còn lại vẫn được xuất.
- `AnonymizeUser(ctx, tx, userID)` chạy trong transaction của `POST /users/{id}:anonymize`. Nếu nó lỗi, toàn bộ thao tác ẩn danh hoá bị huỷ. Hàm này phải idempotent.

### Dataset báo cáo: `module.DatasetProvider`

Module khai dataset (chỉ số, chiều, bộ lọc có kiểu, quyền, trần dòng) bằng `Extensions.Datasets`. Registry của lõi
kiểm quyền cho người xem hiện tại, kiểm truy vấn theo allowlist, chạy provider với timeout và chỉ trả dữ liệu đã gộp
(`GET /datasets`, `POST /datasets/{dataset_id}:query`, `Deps.Datasets`). Provider của dataset `Scoped` tự thu hẹp dòng
theo phạm vi của người xem (`Authz.ScopeFilter`); dựng SQL bằng `go/platform/dataset` (`Source`, `Run`). Plugin khai id
trong `capabilities.datasets` (cung cấp) và `capabilities.datasets_read` (truy vấn). Chi tiết và quy tắc phân quyền:
[reporting.md](../../en/guides/reporting.md).

## Việc chạy nền

### Timeout cho job và subscriber

Ở 1.x handler job và subscriber event mặc định **không có timeout**. Bật theo từng handler bằng `Timeout`, hoặc cho mọi handler chưa khai bằng cấu hình `jobs.handler_timeout` (env `WEBKIT_JOBS_HANDLER_TIMEOUT`, ví dụ `5m`):

```go
{Name: "inventory.refresh", Timeout: 2 * time.Minute, Handle: m.refresh}                             // module.JobHandler
{Name: "inventory.on_user_disabled", Event: "user.disabled", Timeout: 10 * time.Second, Handle: h} // module.Subscription
```

- `Timeout` khác 0 thắng cấu hình. Số âm: không timeout kể cả khi cấu hình có đặt. Với subscription giao theo lô, `Timeout` áp cho cả lô.
- Quá hạn thì context bị huỷ. Handler trả lỗi sau đó tính là một lần thử thất bại (mã `handler_timeout`, retry và backoff như thường). Handler vẫn trả `nil` thì tính là thành công, để không lặp lại tác động đã làm. Cả hai trường hợp đều ghi log và tăng `webkit_handler_timeouts_total{module, kind}` (`kind`: `job` hoặc `event`).
- Go không dừng được goroutine: handler phải truyền `ctx` xuống mọi lời gọi I/O. Handler bỏ qua `ctx` vẫn giữ worker (và lease của job) cho tới khi tự trả về.
- Huỷ giữa chừng có thể để lại tác động dở dang; handler phải idempotent.
- `jobs.handler_timeout` áp cả cho job dài của lõi (export, import, dọn dữ liệu). Đặt nó lớn hơn job dài nhất đang chạy thật.

Cách chọn giá trị:

- **Job:** lấy p99 và giá trị lớn nhất của `webkit_job_handler_duration_seconds` (theo `module`) ở môi trường thật, rồi chừa dư vài lần. Histogram này dừng ở 300 s; job dài hơn thì đo từ log hoặc bảng `core.jobs`.
- **Subscriber event:** mặc định mỗi pod chỉ có một dispatcher (xem mục dưới), nên trần thông lượng là 1 / (ghi sổ + thời gian handler), và một handler chậm làm mọi subscription khác phải chờ. Số đo tham khảo (máy đang tải nặng): handler rỗng khoảng 148 event/s, handler 10 ms khoảng 54 event/s; một subscriber ngủ 1 s làm event kế tiếp của subscriber khác chờ hơn 1 s. Vì vậy đặt timeout subscriber ở mức giây; việc lâu hơn thì enqueue job trong subscriber.
- Khi handler còn chạy, dispatcher gia hạn lease của delivery, nên replica khác không nhận lại nó; lease 10 phút chỉ áp cho delivery của process đã dừng hoặc mất kết nối DB. Handler treo và bỏ qua `ctx` giữ delivery tới khi process khởi động lại.
- Handler của plugin phải chờ slot worker của plugin (`limits.job_workers`) khi các slot đã bận. Thời gian chờ này tính vào timeout.
- Subscriber chưa có metric thời gian chạy; đo bằng metric hoặc trace của chính handler trước khi đặt giá trị sát.

### Lease của job

Worker giữ (claim) một lần chạy job trong một khoảng lease và gia hạn nó mỗi lease/3 khi `Handle` còn chạy, nên job dài không bị mất claim. Khi replica đang chạy job dừng đột ngột, replica khác nhận lại job khoảng một lease sau lần gia hạn cuối. Đặt `JobHandler.Lease` cho từng job (ví dụ `20 * time.Second` cho job chạy thường xuyên, không được chờ lâu sau sự cố), hoặc `jobs.lease_duration` (env `WEBKIT_JOBS_LEASE_DURATION`, mặc định `5m`) cho mọi job chưa khai. Giá trị dưới 5s được nâng lên 5s. Lease không phải timeout: nó không huỷ handler.

```go
{Name: "inventory.heartbeat", Schedule: "* * * * *", Lease: 20 * time.Second, Handle: m.heartbeat} // module.JobHandler
```

### Nhiều dispatcher event

`events.concurrency` (env `WEBKIT_EVENTS_CONCURRENCY`, mặc định `1`) là số dispatcher mỗi pod. Chỉ tăng nó thôi thì chưa đủ để chạy song song: subscription phải khai thêm `Unordered`.

```go
{Name: "inventory.index_resource", Event: "inventory.resource.created", Unordered: true, Handle: h} // module.Subscription
```

- Subscription không khai `Unordered` dùng chung một làn: mỗi process chạy nhiều nhất một delivery loại này tại một thời điểm, theo thứ tự `next_attempt_at` như khi chỉ có một dispatcher. Giữa nhiều replica (và khi delivery bị retry) vốn không có bảo đảm thứ tự.
- Subscription `Unordered` chạy song song với subscription khác và với chính nó, tối đa `events.concurrency - 1` delivery, để một subscriber treo không chiếm hết dispatcher. Với `events.concurrency: 2`, một subscription `Unordered` vẫn chỉ chạy một delivery mỗi lúc. Handler phải idempotent và không phụ thuộc thứ tự.
- Giới hạn trên là cho một subscription. Nhiều subscriber treo cùng lúc vẫn có thể chiếm hết dispatcher, nên giữ timeout.
- Mỗi dispatcher đang chạy handler có thể dùng kết nối DB: `db.max_conns` phải đủ cho `jobs.concurrency`, `events.concurrency` và request.

### Dọn dẹp khi tắt: module.Closer

Module có thể cài thêm `Close(ctx context.Context) error`. Hàm này được gọi khi ứng dụng tắt, theo thứ tự đăng ký ngược:

- sau khi HTTP server và mọi Runner đã dừng;
- trước khi pool DB đóng.

Ctx của hàm có hạn 30s. Nếu hàm trả lỗi, lỗi chỉ được ghi log, không chặn các module khác. Dùng để flush buffer, đóng kết nối ra ngoài hoặc pool riêng của module.

## Lưu trữ file: `Deps.Storage`

`Deps.Storage` (`module.Storage`) là kho object của module. Mỗi key nằm trong namespace riêng (tên module hoặc id
plugin), nên hai plugin dùng cùng key cũng không thấy object của nhau. Byte được lưu ở nơi người vận hành cấu hình:
bảng `core.storage_chunks` (mặc định) hoặc bucket tương thích S3 (`storage.backend: s3`, ký SigV4 bằng client và
credential của lõi). Plugin không bao giờ thấy credential, tên bucket hay URL nội bộ. Vì vậy luật egress/SSRF không áp
cho Storage.

```go
info, err := d.Storage.Put(ctx, "reports/2026-12.pdf", r, module.PutOptions{ContentType: "application/pdf", Filename: "Báo cáo.pdf", MaxSize: 5 << 20})
rc, info, err := d.Storage.Get(ctx, key)            // stream, nhớ Close
info, err = d.Storage.Stat(ctx, key)                 // module.ErrNotFound khi không có
page, err := d.Storage.List(ctx, "reports/", token, 100)
url, err := d.Storage.PresignGet(ctx, key, module.PresignOptions{TTL: 10 * time.Minute}) // "/api/v1/files/<token>"
err = d.Storage.Delete(ctx, key)                     // audit storage.object.delete (namespace, key, size)
```

- `Put` chạy theo luồng (stream) và giữ chỗ trong quota dần theo byte tới (256 KB đầu, tối đa 8 MB mỗi bước), nên byte
  đang tải lên cũng tính vào quota. Ghi đè chỉ giữ phần lớn hơn bản cũ. Byte ghi vào kho dưới dạng phiên bản `pending` và chỉ hiện ra (`committed`) khi transaction cuối
  kiểm lại quota và trả phần giữ chỗ. Put đứng yên lâu hơn `storage.pending_ttl` (1 giờ) bị dọn và
  trả lỗi. Ghi đè thì nguyên tử: người đọc thấy bản
  cũ hoặc bản mới, không bao giờ thấy lẫn. Các lỗi có thể gặp: `ErrObjectTooLarge`, `ErrStorageQuota` (byte hoặc số
  object), `ErrInvalidObjectKey`. Với `PutOptions.Scan` còn có `ErrInfected` và `ErrScanUnavailable`.
- `PresignGet` trả URL cùng origin. Token ký HMAC, hết hạn mặc định sau 5 phút (tối đa 1 giờ) và gắn với đúng phiên bản
  object: sau khi object bị Put lại hoặc Delete, hoặc khi plugin sở hữu bị tắt, URL cũ trả 404. Lõi tự stream file; trình duyệt không nói chuyện với
  bucket. Phản hồi luôn kèm `nosniff`, CSP `sandbox` và mặc định `attachment`. Chỉ ảnh và PDF được hiện inline khi gọi
  với `Inline: true`.
- Plugin cần khai `capabilities.storage: {quota_mb, max_object_mb, max_objects}`. Giá trị bị kẹp bởi trần của lõi
  (`storage.max_quota_mb`, `storage.max_object_mb`, `storage.max_objects`). Năng lực này hiện trong phần khác biệt khi
  duyệt và bị giao với bản đã duyệt: bản cập nhật tăng quota chưa có hiệu lực cho tới khi được duyệt. Plugin không khai
  thì mọi lời gọi trả `ErrStorageNotDeclared`. Module lõi và module thường dùng trần của lõi.
- Metric: `webkit_storage_operations_total{namespace,op,result}`, `webkit_storage_usage_{bytes,objects}`,
  `webkit_storage_quota_bytes`, `webkit_storage_bytes_{written,read}_total`, `webkit_storage_scans_total`.
- Byte bị thiếu hay cụt trong kho là lỗi khi đọc (`io.ErrUnexpectedEOF`, hoặc `ErrNotFound` khi mất hết), không phải
  một file ngắn trông như đầy đủ: luôn kiểm lỗi trả về của `Read`/`io.Copy`.
- Ghi dở dang (crash giữa lúc ghi, ghi đè, xoá) để lại dòng `pending`/`deleting`. Job `storage.reconcile` (5 phút một
  lần) xoá byte của các dòng này rồi xoá dòng.

### Upload: `platform/upload`

```go
r.POST("/items/{id}/files", m.upload, module.Require("item:write"), byID, module.WithTimeout(2*time.Minute))

f, err := upload.Store(r, m.deps.Storage, key, upload.Options{MaxBytes: 10 << 20, Allowed: upload.Images, Scan: true})
if err != nil { apierr.Write(w, r, err); return } // lỗi đã ở dạng problem+json
```

`Store`/`Receive` đọc multipart theo luồng, không đệm cả file. Gói này:
- kiểm `MaxBytes` (413 `payload_too_large` kèm `max_bytes`);
- đoán loại file từ magic bytes và so với allowlist (415 `file_type_not_allowed`). Content-Type và đuôi file do client
  gửi bị bỏ qua; HTML, SVG và XML chỉ qua được khi có mục khớp chính xác;
- làm sạch tên file (chỉ lấy base name, bỏ ký tự điều khiển và ký tự đảo chiều bidi);
- quét virus khi có `Scan` (422 `file_infected`; 503 khi đã cấu hình ClamAV mà ClamAV không phản hồi, tức fail-closed);
- trả 409 `storage_quota_exceeded` khi hết quota.

Trần body multipart của mọi route là `limits.upload_max_mb` (mặc định 10). Idempotency-Key vẫn hoạt động: middleware
spool body và lấy fingerprint theo từng phần (part), không theo boundary. Nhờ vậy client thử lại với boundary mới vẫn
nhận lại phản hồi cũ. Ở web dùng `api.upload(path, formData, { onProgress, signal, idempotencyKey })` (webkit-core,
XHR có tiến độ, CSRF, lỗi theo `code`) và `UploadField` (webkit-ui, nạp lười, có kéo thả, tiến độ, huỷ, thử lại cùng
khoá, aria-live).

### Nhất quán qua nhiều bước: `platform/twophase` (pending → committed)

Dùng khi một thao tác ghi vừa vào DB vừa ra ngoài: một lần Storage put, một service của plugin khác, một HTTP call.

```go
runner := &twophase.Runner{Tx: d.Tx, Table: "inventory.pending_ops", Handlers: map[string]twophase.Handler{
	"attachment.put": {External: verify, Commit: commit, Undo: deleteObject, Rollback: deletePendingRow, MaxAttempts: 3},
}}
op, err := runner.RunWith(ctx, "attachment.put", key, payload, insertPendingRow, streamUploadIntoStorage)
```

Các bước:
1. Một transaction ghi operation `pending` (khoá `(kind, idem_key)` là unique) và chạy `prepare` (dòng nghiệp vụ ở
   trạng thái pending).
2. Bước ngoài chạy ngoài transaction và phải idempotent theo `Op.ID`.
3. Transaction thứ hai chạy `Commit` (đánh dấu committed, audit, event) rồi chuyển operation sang `committed`.

Lỗi, crash hay timeout giữa chừng đều để operation ở `pending`. Reconciler (`runner.Job(name, schedule, grace)`, hoặc
`Reconcile` trong job của bạn; plugin phải khai tên job trong `capabilities.jobs`) xử lý các operation này: thử lại
`External` + `Commit` tối đa `MaxAttempts` lần, quá số lần đó (hoặc gặp lỗi `twophase.Permanent`) thì rollback:
chuyển sang `rolling_back` (từ đó không commit được nữa), gọi `Undo` ngoài transaction, rồi chạy `Rollback` và ghi
`rolled_back`. `Undo` và `Rollback` phải idempotent: chúng có thể chạy lại sau crash, và `Undo` phải thành công cả khi
`External` chưa từng chạy. Bảng tạo từ DDL cũ cần nới CHECK của `state` (mẫu: inventory, migration 202612231205). Các pod lease operation bằng `FOR UPDATE SKIP LOCKED`. Gọi `Run` lần nữa với cùng key sẽ tiếp tục operation
đang pending, phát lại operation đã committed, hoặc trả `ErrRolledBack`. Bảng nằm trong schema của module (DDL:
`twophase.Schema("<schema>.pending_ops")`) vì role plugin không được ghi `core.*`. Metric:
`webkit_twophase_reconciled_total{table,outcome}`. Test các kịch bản crash giữa các bước: `go/platform/twophase/twophase_test.go`.

### Dọn mồ côi: `Extensions.OrphanCollectors`

```go
OrphanCollectors: []module.OrphanCollector{{Name: "inventory.attachments", MinAge: time.Hour, Collect: m.collectOrphans}},
```

Job lõi `storage.orphan_gc` (mặc định `*/15 * * * *`) lần lượt chạy mọi collector. Mỗi collector có deadline
(`storage.orphan_gc.timeout`) và giới hạn số mục mỗi lần chạy (`storage.orphan_gc.limit`). Lỗi hoặc panic của một
collector không chặn các collector khác. Collector của plugin chỉ chạy khi plugin đang bật, và tên phải bắt đầu bằng
`<id>.`. Metric: `webkit_orphan_gc_{collected_total,errors_total,duration_seconds}{collector}`.

### Saga qua event: xoá tệp đính kèm (inventory)

1. Handler `DELETE` đánh dấu dòng `deleting`, publish `inventory.attachment.deleted` và ghi audit `inventory.file_deleted`,
   cả ba trong một transaction.
2. Subscription `inventory.attachment_cleanup` gọi `Storage.Delete(key)` rồi xoá dòng.

Cả hai bước đều idempotent và event được giao ít nhất một lần, nên crash ở bất cứ điểm nào cũng được lần giao lại hoàn
tất. Cùng khuôn đó áp cho các luồng như "báo cáo lưu file vào Storage rồi cập nhật dòng lịch": event mang key xác định
(theo id lịch + kỳ), bước 1 Put (idempotent theo key), bước 2 cập nhật dòng `WHERE last_key IS DISTINCT FROM key`.
Collector dọn những file mà dòng lịch không còn trỏ tới.

Toàn bộ ví dụ nằm ở `plugins/inventory/backend/attachments.go`. Test tích hợp trong `go/webkit`
cho plugin cách ly bao gồm upload, Idempotency-Key, URL ký sẵn, saga xoá, collector và reconciler sau crash.
Sidecar (ffmpeg, Chrome PDF, ClamAV): [plugin-sidecars.md](plugin-sidecars.md).

## Frontend

### Client có kiểu cho module

`npm run gen:api` sinh `schema.d.ts` cho lõi và cho từng spec module:
- `examples/<mod>/api/*.openapi.yaml` → `examples/<mod>/web/api/` và `apps/demo/src/modules/<mod>/api/`;
- `api/<mod>.openapi.yaml` của dự án → `src/modules/<mod>/api/` (hoặc `apps/*/src/modules/<mod>/api/`) nếu thư mục module đã tồn tại.

`npm run check:api` (chạy trong `verify`) báo lỗi khi type lệch spec. Trong module:

```ts
// modules/inventory/api/client.ts
import { createTypedClient, useAuth } from '@hieunyit/webkit-core';
import type { paths } from './schema';
export function useInventoryApi() {
  const { api } = useAuth();
  return useMemo(() => createTypedClient<paths>(api), [api]);
}
// trong trang
const inv = useInventoryApi();
await inv.GET('/resources', { query: { label: 'env:prod', page_token } });   // query/response có kiểu
await inv.POST('/resources', { body: { name, kind, labels }, idempotencyKey }); // sai field là lỗi tsc
```

Ví dụ đầy đủ ở `plugins/inventory/frontend/pages/ResourceList.tsx`.

### i18n của module và route trùng

- Bundle `i18n.vi/en` của mọi module được nạp song song ngay khi gọi `createApp`. Shell chỉ vẽ sau khi nạp xong: nó chờ trong `<Suspense>` qua `createModuleI18nResource`, nên không còn nháy key thô. Nếu một bundle lỗi, app không bị chặn (lỗi ghi ra console, giao diện hiện key).
- `validateModules` (gọi trong `createApp`) ném `ModuleValidationError` khi hai route cùng khớp một URL. So khớp qua `routeConflictKey`: bỏ `/` cuối, coi `$id`, `:id`, `{id}` là như nhau. Ví dụ thông báo: `Duplicate route path "/items/$itemId" declared by modules "a" ("/items/$id") and "b"`. Module không được khai `/` hay các tiền tố của shell: `/login`, `/settings`, `/admin`, `/inbox`, `/forgot`, `/reset`, `/invite`, `/reactivate`, `/email`, `/session-expired`.
- Muốn bắt lỗi ngay lúc CI thay vì lúc mở app: thêm một test `validateModules([inventory, billing, ...])`.

### Slot dạng tab, icon và breadcrumb

- `user.detail.tabs` và `settings.personal.tabs`: chỉ entry của tab đang mở được mount và tải lười (`<Slot onlyId>`), các tab khác không tải chunk.
- Icon: khai `icons: { box: BoxIcon }` trong `defineModule`, rồi dùng `nav[].icon: 'box'`. Icon của module bổ sung hoặc ghi đè bộ icon mặc định của shell.
- Breadcrumb: `routes[].title` là key i18n trong namespace của module (`title: 'title.detail'` → `inventory:title.detail`) hoặc chữ thường. Route có tham số (`/resources/$id`) cũng nhận nhãn này. Nhãn cập nhật khi đổi ngôn ngữ.

### Chọn nhiều dòng và thao tác hàng loạt trên giao diện

- Bảng: `enableSelection` + `bulkActions` trên `DataTable` (Shift+click chọn dải, Esc bỏ chọn, banner "chọn tất cả N kết quả"). Bố cục cột tự lưu vào `preferences.table_layouts[tableId]`.
- Action: `defineBulkAction({ id, label, icon, permission, mode, confirm, supportsFilter, appliesTo, paramsForm, run })` trong trang, rồi `useBulkTable({ tableId, actions, filter })` (webkit-app). Hook này lo kiểm quyền, xác nhận, chia lô ≤200, tiến độ, kết quả từng dòng và thử lại.
- Module góp action vào bảng bất kỳ qua slot `list.bulkActions`: `defineBulkAction({ tables: ['inventory.resources'], permission, ... })`. Bắt buộc khai `permission` và `tables`.
- Chi tiết và ví dụ: [bulk-actions.md › Frontend](bulk-actions.md#frontend). Ví dụ đầy đủ: `plugins/inventory/frontend/bulk.ts` và `pages/ResourceList.tsx`.
