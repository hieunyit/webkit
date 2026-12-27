# Endpoint MCP của webkit

Để tra cứu repository và SDK trên máy của bạn, dùng [MCP cho developer qua stdio](../../ai/DEVELOPER-MCP.md). Server đó chạy riêng và không cần token cá nhân.

Webkit có một endpoint MCP Streamable HTTP tuỳ chọn, không giữ trạng thái, tại `POST /mcp`. Endpoint mặc định tắt và được quản lý ở **Admin → System settings → MCP integration**. Không đặt secret của MCP hay token vào cấu hình triển khai.

## Bật và kết nối

1. Trong Admin → System settings, bật **MCP endpoint** rồi lưu. URL của endpoint là `https://<your-webkit-host>/mcp`.
2. Đăng nhập bằng người dùng sẽ sở hữu tích hợp, mở Personal settings → API tokens và tạo một token cá nhân có tên.
3. Chọn `mcp:connect` và chỉ những quyền nghiệp vụ mà MCP client cần. Quyền có hiệu lực là phần giao giữa quyền đã chọn cho token và quyền hiện tại của người dùng; khoá người dùng, thu hồi quyền hoặc thu hồi token đều có hiệu lực từ request kế tiếp. Thời hạn token cá nhân vẫn theo chính sách API token thông thường.
4. Cấu hình MCP client dùng Streamable HTTP và đặt `Authorization: Bearer <personal Webkit API token>`. Hãy sao chép secret ngay khi tạo; webkit chỉ lưu hash và không hiển thị lại.

Credential ở đây là API token cá nhân của webkit do người dùng tạo. Nó không phải access token của IdP, và chế độ bearer token riêng này không có endpoint OAuth protected-resource discovery. Với MCP, OAuth là phần tuỳ chọn; client phải dùng token webkit như mô tả ở trên. Xem [đặc tả authorization của MCP](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization).

## Tool có sẵn và phân quyền

Hiện core có `webkit_me`, `webkit_search` và, khi dịch vụ Dataset được bật, `webkit_dataset_catalog` cùng `webkit_dataset_query`. Mọi tool đều cần `mcp:connect`; quyền trên dataset và các giới hạn truy vấn sẵn có do dịch vụ Dataset áp dụng. `webkit_search` chạy đúng phép tìm kiếm của `GET /search` (các provider đang hoạt động, tối đa 20 kết quả). Kết quả của tool bị giới hạn 1 MiB.

Token khoá theo scope (tạo kèm `scope`) kết nối được khi người dùng có `mcp:connect` tại scope đó, và không bao giờ vượt ra ngoài: `webkit_search` hoạt động như `GET /search?scope=<token scope>` (chỉ những provider có khả năng giới hạn kết quả theo scope mới trả lời), các tool dataset áp dụng scope của token qua dịch vụ Dataset, còn tool của plugin, vốn được kiểm tra quyền trên toàn hệ thống, không được cung cấp cho token khoá scope.

Tool bị panic chỉ trả lỗi cho đúng lượt gọi đó; panic được ghi log (và được đếm cho plugin trong `webkit_plugin_panics_total{kind="mcp"}`), còn lượt gọi được audit là thất bại với `panic: true`.

Mỗi lượt gọi tool ghi một sự kiện audit gồm người dùng đã xác thực, ID/tên/tiền tố của token cá nhân, tool, quyền yêu cầu, thành công hay thất bại và thời lượng. Giá trị token gốc và tham số của tool không bao giờ được ghi vào audit log.

Plugin có thể đăng ký tool chỉ đọc qua `module.Extensions.MCPTools`. Mỗi tool phải khai báo một permission, một object schema chặt với `additionalProperties: false`, một hàm kiểm tra tham số và một handler. Tên tool chỉ hiện ra khi plugin đang hoạt động và actor hiện tại có permission đã khai báo. Manifest khai báo các tên đã đăng ký dưới `capabilities.mcp_tools`; phần này được review và nằm trong quy trình duyệt/hash capability thông thường. MCP không phải giao diện chạy SQL tổng quát hay gọi hàm tuỳ ý.

## Lưu ý vận hành

Endpoint từ chối cookie, token của service account và credential trong query string. Giá trị `Origin` cùng origin của trình duyệt được chấp nhận; client không gửi header `Origin` có thể kết nối như client native. Lớp HTTP không giữ trạng thái và trả về JSON; không có phiên MCP nào được giữ trong bộ nhớ tiến trình.
