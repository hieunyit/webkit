# Route, validate và lỗi

Dùng khi viết handler HTTP cho module hoặc plugin. API chỉ trả lỗi `application/problem+json`, thông báo bằng tiếng Anh. UI dịch theo `code`.

## Đăng ký route

```go
type Router interface {
	Handle(method, path string, h http.Handler, opts ...RouteOption)
	GET/POST/PUT/PATCH/DELETE(path string, h http.HandlerFunc, opts ...RouteOption)
	Group(prefix string) Router
	Batch(path string, h http.HandlerFunc, opts ...RouteOption) // path phải chứa ":batch"
}
```

Mỗi route có **đúng một** cổng quyền: `module.Require(perms...)` (cần tất cả), `module.Authenticated()` hoặc `module.Public()`. Thiếu hoặc thừa thì ứng dụng không khởi động. `Public` của plugin phải khai ở `capabilities.public_routes` kèm lý do.

| Option | Tác dụng |
|---|---|
| `Scoped(fn)` | scope lấy từ đối tượng đã lưu; `fn` trả `apierr.NotFound()` cho id hỏng |
| `ScopeFromBody(field, module, kind)` | scope từ JSON body (tối đa 1 MiB); không phải UUID là 422, thiếu hoặc null thì kiểm quyền toàn hệ thống |
| `AnyScope(kind)` | qua nếu có quyền ở một scope nào đó của `kind`; handler phải lọc. `AnyScope(module.AnyScopeAll)` cho mọi loại |
| `MergePatch()` | chỉ nhận `application/merge-patch+json`, khác là 415 |
| `RequireIfMatch()` | thiếu `If-Match` là 428 |
| `Summary(text)` | tên trong log và audit |
| `WithTimeout(d)` | thay `server.request_timeout` (mặc định 30s) |
| `Streaming()` | response dài; không đi cùng `WithTimeout` |
| `WithMiddleware(mw...)` | middleware sau guard quyền |
| `NoReplayStore()` | không lưu response cho Idempotency-Key (response chứa bí mật) |

Thứ tự của framework: xác thực (401), quyền (403), `MergePatch` rồi `RequireIfMatch`, validate theo OpenAPI, middleware của bạn, handler. Lời ghi bị từ chối quyền được audit là `authz.permission_denied`.

Scoped cho route theo id:

```go
func (m *InventoryModule) scopeOf(r *http.Request) (*module.ScopeRef, error) {
	id, err := uuid.Parse(chi.URLParam(r, "resource_id"))
	if err != nil {
		return nil, apierr.NotFound()
	}
	sid, err := m.q.GetResourceScope(r.Context(), id)
	if err != nil && !db.IsNoRows(err) {
		return nil, err
	}
	return scopeRefOf(sid), nil
}
```

Path mặc định của plugin là `/<id>`. Khai thêm ở `capabilities.routes`; không được trùng prefix của core.

## Đọc body: `platform/httpx`

- `httpx.Decode(r, &v)`: JSON nghiêm ngặt. Field lạ bị từ chối. Sai `Content-Type` 415, quá 1 MiB 413, cú pháp sai 400.
- `httpx.DecodeOptional`, `httpx.DecodeMergePatch` (chỉ PATCH).
- `httpx.JSON(w, status, v)`, `httpx.Created(w, location, v)`, `httpx.NoContent(w)`, `httpx.Fail(w, r, err)`, `httpx.RequireActor(r)`.

## Validate: `platform/validate`

```go
type resourceInput struct {
	Name   string            `json:"name" validate:"trim,runes=1..120" code:"invalid_format" msg:"Name must be 1-120 characters"`
	Kind   string            `json:"kind" validate:"oneof=server|database|cluster" msg:"Invalid resource kind"`
	Labels map[string]string `json:"labels" validate:"labels"`
}
```

Luật: `trim`, `required`, `runes=MIN..MAX`, `oneof=a|b`, `labels`. Chỉ field export ở cấp trên cùng được kiểm. Tag sai thì panic. Dùng `validate.Decode(r, &v)` (decode + kiểm), `validate.DecodeMergePatch`, hoặc `validate.Fields(&v)` để tự nối thêm lỗi:

```go
errs := validate.Fields(&body)
if body.OwnerUserID == nil {
	errs = append(errs, apierr.Field("/owner_user_id", "required", "owner_user_id is required"))
}
if len(errs) > 0 {
	httpx.Fail(w, r, apierr.Validation(errs...)) // 422
}
```

Import CSV dùng `validate.Columns(errs)` để đổi thành map theo cột.

## Lỗi: `platform/errors` (import tên `apierr`)

| Hàm | Status, `code` |
|---|---|
| `InvalidRequest(msg)` | 400 `invalid_request` |
| `Unauthenticated()` | 401 `unauthenticated` |
| `PermissionDenied(perm)` | 403 `permission_denied` |
| `NotFound()` | 404 `not_found` |
| `AlreadyExists(id)`, `InvalidStateTransition(..)`, `InUse(n)`, `Immutable(..)` | 409 |
| `ETagMismatch()` | 412 `etag_mismatch` |
| `PayloadTooLarge`, `UnsupportedMediaType` | 413, 415 |
| `Validation(fields...)` | 422 `validation_failed` |
| `IfMatchRequired()` | 428 |
| `RateLimited`, `Internal`, `Unavailable` | 429, 500, 503 |

Mã riêng của module đăng ký một lần trong `Init`, rồi dùng `apierr.New`:

```go
apierr.RegisterI18n("inventory.already_archived", http.StatusConflict, "Tài nguyên đã được lưu trữ", "Resource is already archived")
return apierr.New("inventory.already_archived")
```

Mã chưa đăng ký trả 500. Thêm chi tiết bằng `.With(k, v)`, `.WithDetail(..)`, `.WithCause(err)`.

`httpx.Fail` tự ánh xạ: `*module.PermissionError` và `module.ErrPermissionDenied` thành 403, `module.ErrReauthenticationRequired` thành 403 `reauthentication_required`, `module.ErrNotFound` thành 404. Timeout, khoá, deadlock và serialization của PostgreSQL thành 503 kèm `Retry-After`. Mọi lỗi khác thành 500 và giấu chi tiết. `module.ErrInvalidArgument` và `module.ErrUnavailable` **không** tự ánh xạ: handler phải đổi sang lỗi `apierr`.

Lỗi database: `db.NotFound(err)` đổi "no rows" thành 404, `db.IsUniqueViolation(err)` để trả 409.

## OpenAPI

Plugin cài `OpenAPI() []byte` để spec của mình vào `/api/docs`. Trùng path hoặc `operationId` thì không khởi động. Xem [hướng dẫn module](../../vi/guides/module-authoring.md#openapi-của-module-trong-apidocs).

## Test

Dùng `testkit` (xem [Test backend](testing.md)): gọi thiếu quyền chờ 403 `permission_denied`; gọi `Anon()` chờ 401; body sai chờ 422; route có `RequireIfMatch` không header chờ 428.

## Sai lầm hay gặp

- Kiểm quyền trong handler thay vì khai ở route, khiến route không có cổng.
- `http.Error` hoặc JSON lỗi tự chế. Luôn dùng `httpx.Fail`.
- Đưa `err.Error()` vào detail của lỗi 5xx hoặc thông báo tiếng Việt trong API.

## Nguồn

[`router.go`](../../../go/module/router.go), [`webkit/router.go`](../../../go/webkit/router.go), [`httpx`](../../../go/platform/httpx), [`validate`](../../../go/platform/validate), [`errors`](../../../go/platform/errors).
