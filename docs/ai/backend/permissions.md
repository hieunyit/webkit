# Quyền và scope

Có hai lớp riêng. **Capability** trong `plugin.yaml` là quyền kỹ thuật của plugin, được duyệt khi cài. **Permission** là quyền của người dùng hoặc service account, cấp qua role. Đủ capability không cho người dùng thêm quyền, và ngược lại.

## Khai quyền

```go
func (*InventoryModule) Permissions() []module.Permission {
	return []module.Permission{
		module.Perm("resource:read", "Xem tài nguyên", "Read resources", module.RoleOwner, module.RoleEditor, module.RoleViewer),
		module.Perm("resource:write", "Tạo và sửa tài nguyên", "Create and update resources", module.RoleOwner, module.RoleEditor),
	}
}
```

- Mã là `<resource>:<action>`. Plugin khai `capabilities.resources` và `permissions: ["resource:*"]`.
- Role mặc định: `RoleSuperAdmin`, `RoleOwner`, `RoleAuditor`, `RoleEditor`, `RoleViewer`. `GlobalOnly: true` thì không gán theo scope được.

## Kiểm quyền

Ưu tiên khai ở route ([Route và lỗi](routes-and-errors.md)). Trong handler, job, search, export dùng:

```go
type Authz interface {
	Check(ctx context.Context, perm string, scope *module.ScopeRef) error
	ScopeFilter(ctx context.Context, perm, scopeKind string) (module.ScopeSet, error)
}
type ScopeRef struct{ Module, Kind string; ID uuid.UUID }
type ScopeSet struct{ All bool; IDs []uuid.UUID }
```

- `Check` trả `*module.PermissionError` khi thiếu; `httpx.Fail` đổi thành 403.
- `ScopeFilter` trả các scope người gọi có quyền. Đưa vào SQL: `l.AndScope(set, "r.scope_id")`. `All == false` và `IDs` rỗng nghĩa là không thấy gì.
- `scope == nil` nghĩa là kiểm toàn hệ thống. Đối tượng không có scope chỉ người có quyền toàn hệ thống sửa được.
- Loại scope có cây (cha, con) thì cài `ScopeProvider`; quyền ở cha được kế thừa xuống con.

Người gọi: `actor, ok := module.ActorFrom(ctx)`; `SubjectType` là `user` hoặc `service_account`. Đừng giả định là user (ví dụ owner mặc định).

## Capability trong handler

`d.Capabilities.Require(module.CapUsersDirectory)` trả `*module.PermissionError` khi capability chưa được duyệt. `Has(name)` nhận `"<field>:<value>"` hoặc cờ `notify`, `search`, `storage`, `personal_data`.

## Thao tác theo lô và nền

- Bulk action kiểm quyền trên scope của **từng** đối tượng (`batch.Spec.Permission`, `Scope`): [Batch](batch-and-idempotency.md).
- Job không có actor. Lọc dữ liệu theo người thì truyền id trong payload và kiểm lại.

## Lỗi

| Tình huống | Kết quả |
|---|---|
| Không đăng nhập | 401 `unauthenticated` |
| Thiếu quyền | 403 `permission_denied`, có `required_permission` |
| Cần xác thực lại | 403 `reauthentication_required` |
| Đối tượng ngoài scope khi xem list | không xuất hiện |

Service account không tự cấp thêm quyền được cho chính nó hay cho người điều khiển nó ([`escalation.go`](../../../go/internal/core/rbac/escalation.go)).

## Test

```go
e := testkit.New(t, testkit.Allow("resource:read"), inventory.Module()) // không cần DB: quyền bị chặn trước query
w := e.Do("POST", "/api/v1/resources", body) // 403, w.ProblemCode() == "permission_denied"
```

`testkit.AllowScopes(id)` cho quyền chỉ ở các scope đó. Test luôn một trường hợp bị từ chối và một trường hợp ngoài scope.

## Sai lầm hay gặp

- Route `Authenticated()` rồi quên kiểm quyền.
- Chỉ ẩn nút ở [UI](../frontend/permissions.md). Backend mới là nơi quyết định.
- Search hoặc export không lọc scope: xem [Extensions](extensions.md).

## Nguồn

[`deps.go`](../../../go/module/deps.go), [`router.go`](../../../go/module/router.go), [`ScopeProvider`](../../../go/module/ext.go), [`ext.go` của inventory](../../../plugins/inventory/backend/ext.go).
