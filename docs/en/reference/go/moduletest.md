# `go/module/moduletest`

Tier: test-support. Source: [fixtures.go](../../../../go/module/moduletest/fixtures.go) and the files next to it. Examples: [directory_test.go](../../../../go/module/moduletest/directory_test.go), [example_test.go](../../../../go/module/moduletest/example_test.go).

In-memory fakes for plugin unit tests, **no DB needed**.

```go
func New(t testing.TB) *Kit // Kit{Directory, Capabilities, Datasets, Workspace, Integrations, Config, Clock, Stats}
func (k *Kit) Deps() module.Deps
```

`New` approves the four directory views in advance. `Deps()` has `Directory`, `Capabilities`, `Datasets`, `Workspace`, `Integrations`, `CoreStats`, `Clock`, `Config`, `Log` (discarded) and `Go` (cancelled and awaited when the test ends). **`DB`, `Tx`, `Audit`, `Authz`, `Users` and `Events` are `nil`**: test code that needs them with the [testkit](testkit.md), or assign a fake yourself.

| Fake | What it does |
|---|---|
| `Directory` (`NewDirectory`) | `AddUser`, `AddGroup`, `AddMember`, `RemoveMember`, `PutUser`, `PutGroup`, `Deny`, `FailWith`, `Calls` (catches N+1), `SetClock`, `SetCapabilities` |
| `Capabilities` (`NewCapabilities`, `CapabilitiesFromManifest`) | `Grant`, `Revoke`, `Has`, `Set()` |
| `Datasets` (`NewDatasets`) | `Add(spec, fn)`, `AddProvider`, `Deny`, `Queried` |
| `Workspace` (`NewWorkspace`, `WorkspaceOptions`) | a real workspace on `t.TempDir()`, `Sweep`, `Dir` |
| `Integrations` (`NewIntegrations`) | `Declare`, `Approve(id, client)`, `Unapprove` |
| `Config` (`NewConfig`) | `Set`; `Decode` is strict like the core |
| `Clock` (`NewClock`) | `Advance`, `Set`; it does not move by itself |
| `CoreStats` | the fields `Audit`, `Logins`, `Err` |

`FoldName(s)` is the directory's name comparison key (Vietnamese accents removed, lower case).

```go
k := moduletest.New(t)
k.Directory.AddUser("An")
k.Capabilities.Revoke(module.CapUsersDirectory)
_, err := k.Deps().Directory.Users.Page(ctx, module.PageRequest{})
// errors.Is(err, module.ErrPermissionDenied)
```

Grant a dataset with `k.Capabilities.Grant("datasets_read:<id>")`; without the grant `Query` returns `ErrNotFound`.
