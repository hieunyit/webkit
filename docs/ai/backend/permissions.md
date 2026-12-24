# Quyền và scope

Khai báo quyền trong `Permissions() []module.Permission`, ví dụ `module.Perm("resource:read", "Xem tài nguyên", "Read resources", module.RoleViewer)`. Đặt `GlobalOnly` khi quyền chỉ cấp toàn hệ thống. Gắn `module.Require("resource:read")` vào route. Route phải chọn một trong `Require`, `Authenticated` và `Public`. Với `Require`, router mặc định yêu cầu đủ các quyền liệt kê ở cấp hệ thống. [Permission](../../../go/module/module.go), [router options](../../../go/module/router.go), [router guard](../../../go/webkit/router.go).

- Đọc/sửa một bản ghi có scope dùng `module.Scoped(fn)`. `fn` lấy scope từ hàng đã lưu, hoặc từ tham số đường dẫn đại diện trực tiếp cho scope. Tạo mới có thể dùng `module.ScopeFromBody("scope_id", mod, kind)`.
- List dùng `module.AnyScope(kind)` để qua cổng router. Trong handler gọi `d.Authz.ScopeFilter(ctx, perm, kind)`. Truyền lỗi từ `ScopeFilter` ra ngoài. Khi `ScopeSet.All` là false, áp `IDs` vào cả truy vấn trang và count, trả tập rỗng nếu danh sách ID rỗng.
- Chỗ cần kiểm quyền trực tiếp dùng `d.Authz.Check(ctx, perm, &module.ScopeRef{Module: mod, Kind: kind, ID: id})`. Context chứa actor từ middleware. Scope `nil` nghĩa là toàn hệ thống. `AnyScope(module.AnyScopeAll)` là ngoại lệ OR ở router và cần kiểm lại scope chính xác trong handler. [Authz](../../../go/module/deps.go).

Khi cấp role cho service account, chặn tự cấp quyền qua tài khoản do mình sở hữu, tạo hoặc cấp token, trừ super admin đã xác thực nâng cao. Core xét owner, bảng `core.service_account_controllers` và audit cũ để hỗ trợ pod đang chạy bản trước trong lúc nâng cấp. [Kiểm tra cấp role](../../../go/internal/core/rbac/escalation.go), [truy vấn quan hệ](../../../go/internal/core/rbac/queries/rbac.sql).

Kiểm tra actor có quyền đúng scope, sai scope, quyền toàn hệ thống và list count ngoài scope. Xem [Inventory handlers](../../../plugins/inventory/backend/handlers.go) và [RBAC matrix](../../../go/internal/core/rbac/matrix_test.go).
