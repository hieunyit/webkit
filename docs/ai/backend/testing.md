# Test backend

| Cần kiểm | Dùng |
|---|---|
| Logic với SDK giả (directory, capability, datasets, workspace, clock) | [`go/module/moduletest`](../../../go/module/moduletest) |
| Route, quyền, lỗi, không cần DB | `testkit.New` |
| Ghi, audit, scope, migration | `testkit.NewWithDB` và PostgreSQL |
| Hợp đồng OpenAPI | `testkit/contract.Middleware` |
| Manifest và code | `webkit-plugin check` |

## testkit

```go
e := testkit.New(t, testkit.Allow("resource:read"), inventory.Module()) // không DB: chỉ đường bị chặn trước query
w := e.Do("POST", "/api/v1/resources", map[string]any{"name": "x"})
// w.Code == 403, w.ProblemCode() == "permission_denied"

e = testkit.NewWithDB(t, testkit.Allow("resource:read", "resource:write"), testkit.AuditCore(), inventory.Module())
w = e.Do("PATCH", path, body, testkit.ContentType("application/merge-patch+json"), testkit.Header("If-Match", `"v1"`))
```

- `testkit.AllowScopes(ids...)`: quyền chỉ ở các scope đó.
- `testkit.Anon()`, `testkit.As(userID)`, `testkit.NewUser(t, pool)`.
- `testkit.AuditCore()`, `testkit.ReportingCore()`: thêm core vào app.
- `testkit.NewWithDBContract(t, authz, "../api/x.openapi.yaml", mods...)`: kiểm response theo spec.
- `testkit.CheckPluginMigrations(t, plugin)`, `testkit.QueryCounter.Budget` để chặn N+1.

DB lấy từ `WEBKIT_TEST_DB`; không đặt thì test bị **skip** (`WEBKIT_TEST_REQUIRE_DB=1` biến skip thành fail). Đọc kết quả để không nhầm skip với pass. `ResetModuleSchema` xoá schema, chỉ chạy khi tên DB có `test` hoặc `WEBKIT_TEST_ALLOW_DROP=1`.

## moduletest

```go
k := moduletest.New(t)
u := k.Directory.AddUser("Nguyễn Văn An")
k.Capabilities.Revoke(module.CapUsersDirectory) // đường bị từ chối
k.Clock.Advance(2 * time.Hour)
deps := k.Deps()
```

Fake từng phần: `NewDirectory`, `NewCapabilities`, `CapabilitiesFromManifest`, `NewDatasets`, `NewWorkspace`, `NewConfig`, `NewClock`.

## Thay deps trong app đầy đủ

```go
app := webkit.New(&config.Config{}).UseCore(testkit.AuditCore()).Use(inventory.Module()).
	SetDeps(func(d *module.Deps) { d.Authz = authz; d.Notify = fakeNotify })
```

Xem `newEnv` trong [`module_test.go`](../../../plugins/inventory/backend/module_test.go). Test chạy bằng `plain module` nên chưa kiểm cách ly plugin; cách ly kiểm ở CI và bằng `webkit-plugin check`.

## Checklist cho một thay đổi

1. Thành công: status, `ETag`, `Location`.
2. 401, 403, ngoài scope.
3. 409, 412, 422, 428.
4. Đúng một dòng audit, không dòng khi lỗi.
5. Job, subscriber chạy hai lần cho cùng kết quả.

Lệnh và thứ tự chạy: [TASKS](../TASKS.md#vòng-lặp-nhanh-và-bước-chốt).

## Nguồn

[`testkit.go`](../../../go/testkit/testkit.go), [`moduletest_test.go`](../../../go/module/moduletest/moduletest_test.go).
