# Directory cho plugin isolated

`d.Directory` chứa `Users`, `Groups`, `Memberships` và truy vấn bằng pool/role của plugin. Kiểm tra `d.Directory.Available()` nếu code cũng chạy ngoài isolation. Quyền được duyệt trong `capabilities.core_read` quyết định dữ liệu trả về. [Directory SDK](../../../go/module/directory.go).

| Phương thức | Capability |
| --- | --- |
| `Users.Get`, `Users.GetMany` | `users_directory` hoặc `users_public` |
| `Users.Search`, `Users.Page` | `users_directory` |
| `Groups.*` | `groups_public` |
| `Memberships.*` | `group_members_public` |

Bổ sung tên vào danh sách bằng `module.LoadUsers(ctx, d.Directory.Users, ids)` hoặc `module.UserNames(ctx, d.Directory.Users, ids)`. Helper loại ID trùng/rỗng, chia tối đa 500 ID mỗi truy vấn và bỏ ID không tồn tại khỏi map. Directory trả tên, trạng thái và thời gian tạo nếu quyền cho phép. Dùng `d.Users` với `users_contact` cho email.

Dùng `Users.Search(ctx, query, module.PageRequest{After: cursor, Limit: 50})`. Lấy `page.Next` cho lần sau với cùng query. Trang đầy có thể còn cursor dẫn đến trang rỗng. Để kiểm tra thành viên theo lô, dùng `Memberships.MembersPage` rồi lấy tên bằng `LoadUsers`.

Kiểm tra quyền thiếu qua `errors.Is(err, module.ErrPermissionDenied)`, cursor lỗi qua `ErrInvalidArgument` và ID thiếu qua `ErrNotFound` cho `Get`. Xem [hướng dẫn Directory](../../guides/core-api/directory.md) và [fake test](../../../go/testkit/directory.go).
