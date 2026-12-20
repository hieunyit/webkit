# Directory cho plugin

`d.Directory` chứa `Users`, `Groups`, `Memberships`. Plugin isolated truy vấn bằng pool/role của chính nó qua `core_api`. Plugin trusted có cùng interface, kiểu, phân trang và lỗi, đọc `core.*` trên pool role core và giữ cùng quy tắc tìm kiếm, sắp xếp và phân trang với `core_api`. Kiểm tra `d.Directory.Available()` nếu code cũng chạy ngoài isolation. Quyền được duyệt trong `capabilities.core_read` quyết định dữ liệu trả về. [Directory SDK](../../../go/module/directory.go), [adapter](../../../go/internal/platform/pluginiso/sdk_directory.go).

| Phương thức | Capability |
| --- | --- |
| `Users.Get`, `Users.GetMany` | `users_directory` hoặc `users_public` |
| `Users.Search`, `Users.Page` | `users_directory` |
| `Groups.*` | `groups_public` |
| `Memberships.*` | `group_members_public` |

Bổ sung tên vào danh sách bằng `module.LoadUsers(ctx, d.Directory.Users, ids)` hoặc `module.UserNames(ctx, d.Directory.Users, ids)`. Helper loại ID trùng/rỗng, chia tối đa 500 ID mỗi truy vấn và bỏ ID không tồn tại khỏi map. Directory trả tên, trạng thái và thời gian tạo nếu quyền cho phép. Dùng `d.Users` với `users_contact` cho email.

Dùng `Users.Search(ctx, query, module.PageRequest{After: cursor, Limit: 50})`. Lấy `page.Next` cho lần sau với cùng query. `Next` chỉ có khi còn dòng phía sau trang (đọc trước một dòng), nên trang cuối không rỗng. Để kiểm tra thành viên theo lô, dùng `Memberships.MembersPage` rồi lấy tên bằng `LoadUsers`.

Phía isolated, `core_api.users_search` dùng khoảng tiền tố trên chỉ mục tên đã chuẩn hóa và chỉ mục từ trong tên. `core.plugin_may_read` tái sử dụng kế hoạch truy vấn theo phiên PostgreSQL và đọc grant cùng bản duyệt hiện tại ở mỗi lượt gọi. [Migration tìm kiếm](../../../go/internal/migrations/core/202612290500_users_search_plan.sql), [migration kiểm quyền](../../../go/internal/migrations/core/202612290501_plugin_read_plan.sql).

Hỏi quyền đã duyệt trước khi đồng bộ bằng `d.Capabilities.Has(module.CapUsersDirectory)` hoặc `d.Capabilities.Require(module.CapUsersDirectory)` (trả `*module.PermissionError`). Kiểm tra quyền thiếu qua `errors.Is(err, module.ErrPermissionDenied)`, cursor lỗi qua `ErrInvalidArgument` và ID thiếu qua `ErrNotFound` cho `Get`. Xem [hướng dẫn Directory](../../guides/core-api/directory.md) và [fake test](../../../go/testkit/directory.go).
