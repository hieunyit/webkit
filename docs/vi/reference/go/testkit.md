# `go/testkit` và `go/testkit/contract`

Tier: test-support. Nguồn: [testkit.go](../../../../go/testkit/testkit.go), [querycount.go](../../../../go/testkit/querycount.go), [xpermission.go](../../../../go/testkit/xpermission.go), [contract](../../../../go/testkit/contract). Ví dụ: [example_test.go](../../../../go/testkit/example_test.go), [inventory module_test.go](../../../../plugins/inventory/backend/module_test.go).

App trong process, DB test, user giả, quyền giả.

```go
func New(t *testing.T, authz Authz, mods ...module.Module) *Env       // không DB
func NewWithDB(t *testing.T, authz Authz, mods ...module.Module) *Env // cần WEBKIT_TEST_DB
func NewWithDBContract(t *testing.T, authz Authz, spec string, mods ...module.Module) *Env
func Allow(perms ...string) Authz       // quyền toàn hệ thống
func AllowScopes(ids ...uuid.UUID) Authz // mọi quyền, chỉ trên các scope này
func (e *Env) Do(method, path string, body any, opts ...ReqOpt) Resp
```

`Env{T, App, Pool, Actor}`. `ReqOpt`: `Anon()`, `As(id)`, `Header(k, v)`, `ContentType(ct)`. `Resp` là `*httptest.ResponseRecorder` thêm `JSON()` và `ProblemCode()`.

- `New`: chỉ thử được đường bị từ chối trước query.
- `NewWithDB`: lõi audit + storage, **xoá và migrate lại** schema của mỗi module, có `Idempotency-Key`, kiểm mọi trao đổi theo OpenAPI lõi. Không có `WEBKIT_TEST_DB` thì test bị skip, hoặc fail khi `WEBKIT_TEST_REQUIRE_DB=1`.
- Chỉ xoá schema khi tên DB có từ `test` (ví dụ `webkit_test`) hoặc `WEBKIT_TEST_ALLOW_DROP=1`.

```go
e := testkit.New(t, testkit.Allow(), pingModule{})
w := e.Do(http.MethodPost, "/api/v1/ping", nil)
if w.Code != http.StatusForbidden || w.ProblemCode() != "permission_denied" {
	t.Fatalf("got %d %s", w.Code, w.Body.String())
}
```

## Công cụ khác

| Hàm | Dùng cho |
|---|---|
| `ConnectDB(t)`, `ResetModuleSchema(t, pool, m)`, `NewUser(t, pool)` | Tự lắp app. |
| `AuditCore()`, `ReportingCore()` | Component lõi lẻ cho `UseCore`. `AuditCore` cần `WEBKIT_KEYS_AUDIT_HMAC`. |
| `CheckPluginMigrations(t, p)` | Chạy guard migration của plugin không cần DB. |
| `CheckXPermission(t, routes, known, specs...)`, `XPermissionProblems` | So `x-permission`/`x-public` của OpenAPI với route đã đăng ký (`App.Routes`). |
| `QueryCounter` | Gắn bằng `App.SetDBTracer`; `Budget(t, label, limit, fn)` chặn N+1. Chạy tuần tự (`go test -p 1`). |
| `NewDirectory`, `CoreStats`, `FoldName`, `Directory` | Alias sang [moduletest](moduletest.md). |

## contract

```go
func Middleware(t testing.TB, moduleSpecFiles ...string) func(http.Handler) http.Handler
```

Đặt **ngoài cùng** (`App.Middleware`). Kiểm mọi request/response khớp operation trong `core.openapi.yaml` và spec của module (đường dẫn tính từ thư mục package test); lệch thì fail test. Request sai chỉ bị báo khi server trả dưới 400; response luôn được kiểm. Đường dẫn không có trong spec nào bị bỏ qua.

## Bẫy

- `testkit` không chạy auth thật, rate limit hay CSRF.
- `Env.Do` gửi `Content-Type: application/json`; PATCH có `MergePatch()` cần `ContentType("application/merge-patch+json")`.
