# Quyền và scope

Khai báo quyền trong `Permissions() []module.Permission`, ví dụ `module.Perm("resource:read", "Xem tài nguyên", "Read resources", module.RoleViewer)`. Đặt `GlobalOnly` khi quyền chỉ cấp toàn hệ thống. Gắn `module.Require("resource:read")` vào route. Router mặc định yêu cầu đủ mọi quyền khai báo và kiểm toàn hệ thống. [Permission](../../../go/module/module.go), [router options](../../../go/module/router.go).

- Đọc/sửa một bản ghi có scope dùng `module.Scoped(fn)`. `fn` lấy scope từ hàng đã lưu, hoặc từ tham số đường dẫn đại diện trực tiếp cho scope. Tạo mới có thể dùng `module.ScopeFromBody("scope_id", mod, kind)`.
- List dùng `module.AnyScope(kind)` để qua cổng router. Trong handler gọi `d.Authz.ScopeFilter(ctx, perm, kind)`. Chỉ bỏ điều kiện scope khi `ScopeSet.All` là true, áp `IDs` vào cả truy vấn trang và count, danh sách ID rỗng trả tập rỗng.
- Chỗ cần kiểm quyền trực tiếp dùng `d.Authz.Check(ctx, perm, &module.ScopeRef{Module: mod, Kind: kind, ID: id})`. Context chứa actor từ middleware. Scope `nil` nghĩa là toàn hệ thống. `AnyScope(module.AnyScopeAll)` là ngoại lệ OR ở router và cần kiểm lại scope chính xác trong handler. [Authz](../../../go/module/deps.go).

Kiểm tra actor có quyền đúng scope, sai scope, quyền toàn hệ thống và list count ngoài scope. Xem [Inventory handlers](../../../plugins/inventory/backend/handlers.go) và [RBAC matrix](../../../go/internal/core/rbac/matrix_test.go).
