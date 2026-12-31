# `go/module`: hợp đồng module

Tier: stable (trừ symbol Experimental). Gói chỉ khai kiểu và interface, lõi cài đặt chúng. Nguồn: [module.go](../../../../go/module/module.go), [router.go](../../../../go/module/router.go), [write.go](../../../../go/module/write.go), [deps.go](../../../../go/module/deps.go), [ext.go](../../../../go/module/ext.go). Ví dụ: [example_test.go](../../../../go/module/example_test.go), plugin [inventory](../../../../plugins/inventory/backend/module.go).

Trang liên quan: [dịch vụ trong Deps](module-services.md), [plugin và manifest](module-plugin.md).

## `Module`

```go
type Module interface {
	Name() string
	Permissions() []Permission
	Migrations() fs.FS // goose files at FS root, only in the module's own schema; nil = none
	Routes(r Router)   // mounted under /api/v1 after the shared middleware chain
	Jobs() []JobHandler
	Events() []Subscription
	AuditActions() []AuditAction
	Settings() []SettingDef
	Extensions() Extensions
	Init(ctx context.Context, d Deps) error
}
```

- `Name` dạng `[a-z][a-z0-9_]{1,30}`. Nó là tên schema DB, namespace i18n và nhãn log.
- Nhúng `module.Base` để chỉ viết phương thức mình cần. `Base` không cài `Name`.
- `Init` nhận `Deps`; lưu lại để dùng trong handler. Trả lỗi thì app không khởi động (với plugin, xem `critical` trong manifest).
- Interface tuỳ chọn: `Runner` (`Run(ctx) error`, chạy sau mọi `Init`, phải dừng khi `ctx` huỷ), `Closer` (`Close(ctx) error`), `ServiceExporter`, `ServiceConsumer`, `OpenAPIProvider` (`OpenAPI() []byte`), `ServiceProvider` và `RegistryAware` (không dành cho plugin).

## Khai báo quyền, audit, cấu hình

```go
func Perm(code, vi, en string, roles ...string) Permission
func Action(code, vi, en string) AuditAction
func (a AuditAction) WithFields(fields ...string) AuditAction
func Column(key, vi, en string) ColumnDef
```

- `Permission{Code, Description, GlobalOnly, DefaultRoles}`. `GlobalOnly` chỉ gán toàn hệ thống. Role sẵn: `RoleSuperAdmin`, `RoleOwner`, `RoleAuditor`, `RoleEditor`, `RoleViewer`. Super admin luôn có mọi quyền.
- `AuditAction.Fields` là allowlist khoá của `AuditEntry.Changes`. Để `nil` thì chỉ giữ giá trị vô hướng và danh sách vô hướng. Khoá kiểu password, token, secret luôn bị chặn.
- `SettingDef{Key, Label, Schema, Default}`: schema là JSON Schema; đọc bằng `Deps.Settings`.

## Route và quyền

```go
type Router interface {
	Handle(method, path string, h http.Handler, opts ...RouteOption)
	GET, POST, PUT, PATCH, DELETE(path string, h http.HandlerFunc, opts ...RouteOption)
	Group(prefix string) Router
	Batch(path string, h http.HandlerFunc, opts ...RouteOption)
}
```

`path` tính từ `/api/v1`; framework không tự thêm tên module. Mỗi route thường phải có **đúng một** trong `Require`, `Authenticated`, `Public`, nếu không app từ chối khởi động.

| Option | Router làm gì |
|---|---|
| `Require(perms...)` | Cần **tất cả** quyền. Kiểm toàn hệ thống, hoặc trên scope của `Scoped`/`ScopeFromBody`. |
| `Authenticated()` | Chỉ cần đăng nhập (session hoặc token). |
| `Public()` | Không xác thực. |
| `Scoped(fn ScopeFunc)` | `fn(r)` trả `*ScopeRef`; `nil` thì kiểm toàn hệ thống. Lỗi của `fn` được trả nguyên. |
| `ScopeFromBody(field, mod, kind)` | Đọc UUID ở trường cấp một của body JSON (tối đa 1 MiB). Vắng hoặc `null` thì kiểm toàn hệ thống; không phải UUID thì 422. Không dùng cùng `Scoped`. |
| `AnyScope(kind)` | Cho qua nếu có quyền ở ít nhất một scope loại đó. Handler **phải** tự lọc bằng `Authz.ScopeFilter`. `AnyScope(AnyScopeAll)` chấp nhận **một trong** các quyền ở bất kỳ scope nào; handler phải kiểm scope cụ thể. |
| `MergePatch()` | 415 nếu `Content-Type` không phải `application/merge-patch+json`. |
| `RequireIfMatch()` | 428 nếu thiếu `If-Match`. Handler vẫn phải so version (412). |
| `WithTimeout(d)` | Deadline riêng; mặc định `server.request_timeout` (30 giây). |
| `Streaming()` | Không deadline, không write timeout, tắt buffer ở proxy. Không dùng cùng `WithTimeout`. |
| `WithMiddleware(mws...)` | Chạy sau xác thực và kiểm quyền, ngay quanh handler. |
| `NoReplayStore()` | Response chứa bí mật một lần: không lưu để replay theo `Idempotency-Key`. |
| `Summary(text)` | Mô tả route. |

Tuỳ chọn thử nghiệm `module.MachineOnly` cấp quyền cho route POST của máy bằng một quyền theo phạm vi `<plugin>:runner`. Tuỳ chọn tự thêm quyền này và bật xử lý yêu cầu lặp trong giao dịch. Dùng nó làm tuỳ chọn cấp quyền duy nhất. Handler phải gọi `Deps.Machines.RequireInTx` trong cùng giao dịch với thao tác được bảo vệ.

```go
r.POST("/rollfix/claim", p.claim, module.MachineOnly("rollfix:runner"))
```

Xem [fixture kiểm nâng cấp cuốn chiếu](../../../../tools/contract/testdata/rolling-server/main.go) để đối chiếu route và giao dịch.

Lỗi: không có actor là 401 `unauthenticated`; thiếu quyền là 403 `permission_denied` kèm `required_permission`. Từ chối một thao tác ghi được ghi audit `authz.permission_denied`; GET bị từ chối thì không.

```go
r.PATCH("/resources/{resource_id}", m.handlePatch, module.Require("resource:write"), module.Scoped(m.scopeOf),
	module.MergePatch(), module.RequireIfMatch())
```

## Actor và phân quyền trong handler

```go
func ActorFrom(ctx context.Context) (Actor, bool) // {SubjectType "user"|"service_account", ID, SessionID, Super, IP, RequestID}
func WithActor(ctx context.Context, a Actor) context.Context

type Authz interface {
	Check(ctx context.Context, perm string, scope *ScopeRef) error // nil, hoặc *PermissionError
	ScopeFilter(ctx context.Context, perm, scopeKind string) (ScopeSet, error)
}
```

`ScopeSet{All, IDs}`: `All` nghĩa là không lọc; `All == false` và `IDs` rỗng nghĩa là **không thấy gì**. `ScopeRef{Module, Kind, ID}`; `scope == nil` nghĩa là toàn hệ thống. `errors.Is(err, module.ErrPermissionDenied)` đúng với `*PermissionError`.

## Ghi, audit, event

```go
type Change struct {
	Audit AuditEntry
	Event string // "<module>.<resource>.<verb>"; "" = no event
	Data  any
}
func Write[T any](ctx context.Context, d Deps, fn func(tx pgx.Tx) (T, *Change, error)) (T, error)
func (d Deps) Record(ctx context.Context, tx pgx.Tx, c *Change) error
```

- `Write` chạy `fn` trong một transaction (`Deps.Tx`, hoặc `Deps.DB`), rồi ghi event và audit **trong cùng transaction**. Lỗi ở bất kỳ bước nào rollback tất cả và trả zero value.
- `Change == nil`: commit mà không audit. Chỉ dùng khi không đổi gì (PATCH không đổi, dry run).
- `Deps.Audit == nil` mà có `Change`: trả `ErrNoAudit`. `Deps.Events == nil`: bỏ qua event, audit vẫn ghi.
- Dùng `Record` khi đã ở trong transaction của người khác (`ImportKind.CommitRow`, `OwnershipProvider.Transfer`).

```go
name, err := module.Write(ctx, m.deps, func(tx pgx.Tx) (string, *module.Change, error) {
	// ... SQL trên tx ...
	return "a", &module.Change{Audit: module.AuditEntry{Action: "item.create", TargetType: "item", TargetID: id}}, nil
})
```

`AuditEntry{Action, TargetType, TargetID, Changes, Reason, Scope, BatchID, Result, Fields}`. `Result` là `success` (mặc định), `failure` hoặc `denied`.

## Job và event

```go
type JobHandler struct {
	Name, Schedule string // Schedule: cron; "" = chỉ enqueue
	Handle         func(ctx context.Context, j Job) error
	Obligation     bool          // plugin: vẫn chạy khi plugin bị tắt
	Timeout, Lease time.Duration // 0 = jobs.handler_timeout / jobs.lease_duration (mặc định 5m)
}
type Subscription struct {
	Name, Event string
	Handle      func(ctx context.Context, e Event) error
	Timeout     time.Duration
	Unordered   bool // cho chạy song song khi events.concurrency > 1
}
```

Giao hàng **ít nhất một lần**: handler phải idempotent. Enqueue bằng `Deps.Jobs.Enqueue(ctx, tx, module.EnqueueRequest{Name, Payload, RunAt, Key})`; truyền `tx` để job chỉ tồn tại khi dữ liệu đã commit. `Key` chống trùng. Handler phải tôn trọng `ctx`, Go không dừng được nó.

## Extensions

`Extensions()` trả các hook tuỳ chọn:

| Trường | Interface | Dùng cho |
|---|---|---|
| `Search` | `SearchProvider` (thêm `ScopedSearchProvider`) | `GET /search`. **Provider phải tự lọc theo quyền của actor.** |
| `Scope` | `ScopeProvider` (thêm `ScopeBatchGetter`, `GroupScope`) | Đối tượng scope cho role binding. `GroupScope`: ID scope chính là ID group của lõi; xoá group thì thu hồi các runner `machine_tx` trên đó và xoá các role binding trên scope đó. |
| `Ownership` | `OwnershipProvider` | Chuyển chủ trước khi khoá user. |
| `ImportKinds`, `ExportKinds` | `ImportKind` (`ImportKindV2`), `ExportKind` | `/imports`, `/exports`. Xem [crud.ImportKind](crud.md#import-theo-khoá-tự-nhiên). |
| `Notifications` | `NotificationType` | Loại thông báo gửi qua `Deps.Notify`. |
| `SavedFilters` | `SavedFilterTarget` | Bộ lọc đã lưu. |
| `PersonalData`, `Anonymize` | `PersonalDataProvider`, `AnonymizeProvider` | Xuất và ẩn danh dữ liệu cá nhân. `Anonymize` phải idempotent. |
| `OrphanCollectors` | `OrphanCollector` | Dọn rác của ghi nhiều bước. |
| `Datasets` | `DatasetProvider` | [Báo cáo](module-services.md#dataset). |
| `MCPTools` | `MCPToolProvider` | Công cụ cho MCP gateway. |

## Service giữa các module

```go
func ProvideService[T any](name string, get func() T) ServiceDef
func GetService[T any](s Services, name string) (T, error)
func MustService[T any](s Services, name string) T
```

Bên cung cấp cài `Provides()`, bên dùng cài `Requires()`. Thiếu provider, trùng tên hoặc vòng phụ thuộc làm app không khởi động. Tra trong handler/job, **không** trong `Init` (trả `ErrServicesNotReady`).

## Bẫy thường gặp

- Dùng `AnyScope` rồi quên `ScopeFilter`: route lộ dữ liệu ngoài scope.
- Ghi bằng `Deps.DB` ngoài `Write`: mất audit hoặc audit không cùng transaction.
- Đặt tên audit action hoặc quyền không khai trong manifest (plugin): plugin bị đánh dấu `failed`.

## Test

[moduletest](moduletest.md) cho unit test không DB; [testkit](testkit.md) cho test qua HTTP với Postgres.
