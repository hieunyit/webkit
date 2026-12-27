# Directory cho plugin

Đọc người dùng, nhóm và thành viên của core mà không đụng bảng `core.*`. Dùng cho ô chọn người, gán việc, hiện tên. Chỉ cần tên theo id thì `Deps.Users` cũng đủ.

## API

```go
d.Directory.Users.Get(ctx, id)            // (module.DirectoryUser, error)
d.Directory.Users.GetMany(ctx, ids)       // map theo id
d.Directory.Users.Search(ctx, q, page)    // theo tiền tố tên
d.Directory.Users.Page(ctx, page)
d.Directory.Groups.Get / GetMany / Search / Page
d.Directory.Memberships.MembersPage(ctx, groupID, page)
d.Directory.Memberships.UserGroupsPage(ctx, userID, page)
d.Directory.Memberships.HasMember(...)

type PageRequest struct{ After module.Cursor; Limit int }
type Page[T] struct{ Items []T; Next module.Cursor } // Page.HasMore()
type DirectoryUser struct{ ID uuid.UUID; Name, Status string; CreatedAt time.Time }
```

Giới hạn: mặc định 50, tối đa 100 (thành viên 200), batch 500, mỗi lời gọi 5s. `Directory.Users.Available()` cho biết có dùng được không. Helper: `module.LoadUsers`, `LoadGroups`, `UserNames`, `BatchLoad`, `ClampLimit`.

## Capability

```yaml
capabilities:
  core_read: [users_directory, groups_public, group_members_public]
```

| Lời gọi | Cần |
|---|---|
| `Users.Get/GetMany` | `users_directory` hoặc `users_public` |
| `Users.Search/Page` | `users_directory` |
| `Groups.*` | `groups_public` |
| `Memberships.*` | `group_members_public` |

`Deps.Users` cần `users_public`; thêm `users_contact` mới có email, và email là PII ([users_contact](../../vi/guides/plugin-isolation.md#users_contact-e-mail-là-dữ-liệu-cá-nhân)).

## Ví dụ: kiểm người được gán

```go
func (m *M) checkOwner(ctx context.Context, id uuid.UUID) error {
	_, err := m.deps.Users.Get(ctx, id)
	if errors.Is(err, module.ErrNotFound) {
		return apierr.Validation(apierr.Field("/owner_user_id", "not_found_reference", "Owner not found"))
	}
	return err
}
```

Hiện tên cho cả trang: gom id rồi `GetMany` một lần (không gọi `Get` trong vòng lặp). Xem `expandOwners` trong [`handlers.go`](../../../plugins/inventory/backend/handlers.go).

## Lỗi

| Lỗi | Khi | HTTP |
|---|---|---|
| `*module.PermissionError` | thiếu hoặc chưa duyệt capability | 403 |
| `module.ErrNotFound` | không có id | 404 |
| `module.ErrInvalidArgument` | cursor hoặc tham số sai | handler đổi sang `apierr.InvalidRequest` |
| `module.ErrUnavailable` | core không đáp | handler đổi sang `apierr.Unavailable` |

`httpx.Fail` không ánh xạ hai lỗi cuối.

Người trong danh bạ không được mặc nhiên có quyền trên dữ liệu của bạn. Kiểm quyền bằng [Authz](permissions.md).

## Test

```go
k := moduletest.New(t)
u := k.Directory.AddUser("Nguyễn Văn An")
g := k.Directory.AddGroup("Phòng Hà Nội")
k.Directory.AddMember(g.ID, u.ID)
deps := k.Deps()
k.Capabilities.Revoke(module.CapUsersDirectory) // mọi lời gọi trả PermissionError
```

Ví dụ `Example_picker` và `Example_enrichment`: [`directory_test.go`](../../../go/module/moduletest/directory_test.go).

## Sai lầm hay gặp

- Lấy hết danh bạ về lọc ở Go. Dùng `Search` và phân trang.
- Lưu bản sao tên, email vào bảng của plugin.
- Tự đọc `core.users`: bị từ chối.

## Nguồn

[`directory.go`](../../../go/module/directory.go), [`sdk_directory.go`](../../../go/internal/platform/pluginiso/sdk_directory.go), [danh bạ SQL](../../vi/guides/core-api/directory.md), [giao việc](../examples/user-assignment.md).
