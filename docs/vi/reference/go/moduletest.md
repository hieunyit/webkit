# `go/module/moduletest`

Tier: test-support. Nguồn: [fixtures.go](../../../../go/module/moduletest/fixtures.go) và các file cùng thư mục. Ví dụ: [directory_test.go](../../../../go/module/moduletest/directory_test.go), [example_test.go](../../../../go/module/moduletest/example_test.go).

Bản giả trong bộ nhớ cho unit test plugin, **không cần DB**.

```go
func New(t testing.TB) *Kit // Kit{Directory, Capabilities, Datasets, Workspace, Integrations, Config, Clock, Stats}
func (k *Kit) Deps() module.Deps
```

`New` duyệt sẵn bốn view directory. `Deps()` có `Directory`, `Capabilities`, `Datasets`, `Workspace`, `Integrations`, `CoreStats`, `Clock`, `Config`, `Log` (bỏ log), `Go` (được huỷ và chờ khi test kết thúc). **`DB`, `Tx`, `Audit`, `Authz`, `Users`, `Events` là `nil`**: code cần chúng thì test bằng [testkit](testkit.md), hoặc tự gán fake.

| Bản giả | Việc chính |
|---|---|
| `Directory` (`NewDirectory`) | `AddUser`, `AddGroup`, `AddMember`, `RemoveMember`, `PutUser`, `PutGroup`, `Deny`, `FailWith`, `Calls` (bắt N+1), `SetClock`, `SetCapabilities` |
| `Capabilities` (`NewCapabilities`, `CapabilitiesFromManifest`) | `Grant`, `Revoke`, `Has`, `Set()` |
| `Datasets` (`NewDatasets`) | `Add(spec, fn)`, `AddProvider`, `Deny`, `Queried` |
| `Workspace` (`NewWorkspace`, `WorkspaceOptions`) | workspace thật trên `t.TempDir()`, `Sweep`, `Dir` |
| `Integrations` (`NewIntegrations`) | `Declare`, `Approve(id, client)`, `Unapprove` |
| `Config` (`NewConfig`) | `Set`; `Decode` nghiêm như lõi |
| `Clock` (`NewClock`) | `Advance`, `Set`; không tự chạy |
| `CoreStats` | trường `Audit`, `Logins`, `Err` |

`FoldName(s)` là khoá so tên của directory (bỏ dấu tiếng Việt, chữ thường).

```go
k := moduletest.New(t)
k.Directory.AddUser("An")
k.Capabilities.Revoke(module.CapUsersDirectory)
_, err := k.Deps().Directory.Users.Page(ctx, module.PageRequest{})
// errors.Is(err, module.ErrPermissionDenied)
```

Cấp dataset bằng `k.Capabilities.Grant("datasets_read:<id>")`; chưa cấp thì `Query` trả `ErrNotFound`.
