# Context CLI và Developer MCP

Hai giao diện đọc cùng checkout Webkit. Dùng CLI để lấy một đoạn hướng dẫn vào terminal. Dùng MCP khi agent cần tra cứu nhiều lần trong phiên. Chỉ cần Node.js 20+ và dependency riêng của công cụ. Không cần chạy Webkit, PostgreSQL, Redis hay cấp token cá nhân.

## Cài và thử CLI

Chạy từ gốc bản clone Webkit đầy đủ. Dùng đường dẫn đến script để tránh phụ thuộc vào lệnh cài toàn máy.

```sh
npm ci --prefix tools/webkit-plugin --ignore-scripts
wk=tools/webkit-plugin/bin/webkit-plugin.mjs
node "$wk" context list
node "$wk" context frontend-list
node "$wk" context plugin-lifecycle
node "$wk" context --features crud,directory,audit,notify,dataset --format markdown
node "$wk" sdk describe DirectoryUsers
node "$wk" ui describe FormDialog
node "$wk" capabilities describe iam.membership
node "$wk" api 'GET /resources'
node "$wk" example user-assignment
node "$wk" architecture SCIM
```

Mỗi lệnh nhận `list` khi cần xem tên. Với các lệnh ngoài `context`, ưu tiên khớp chính xác rồi tìm chuỗi con không phân biệt hoa thường. Nhiều kết quả trả danh sách để chọn lại. Chủ đề `context` dùng ID chính xác, hỗ trợ tên rút gọn `notify`, `dataset` và `reporting`.

### Giới hạn đầu ra

Mặc định trả tối đa 6.000 đơn vị UTF-16 của nội dung, có thể đặt từ 256 đến 16.000. Đây là độ dài chuỗi JavaScript, số token thực tế tùy model. Markdown ghi offset tiếp theo ở cuối nếu còn nội dung. JSON trả `{text, nextOffset}`. Dừng khi `nextOffset` là `null`. Giữ nguyên query và dùng offset được trả về. Nếu mã nguồn đổi giữa hai trang, đọc lại từ đầu.

```sh
node "$wk" context --features directory,permissions --format json --max-chars 1000
node "$wk" context --features directory,permissions --format json --max-chars 1000 --offset 1000
```

## Kiểm tra plugin bằng CLI

Cùng entry point hỗ trợ các lệnh thao tác plugin. Dùng `node "$wk" --help` để xem tùy chọn, gồm `new`, `sync`, `add capability`, `explain`, `doctor`, `preflight` và `dev`. Từ gốc repo, truyền ID plugin. Khi chạy từ thư mục con của plugin, các lệnh theo plugin có thể suy ra ID.

```sh
node "$wk" explain inventory --base HEAD
node "$wk" doctor inventory
node "$wk" preflight inventory --fast
```

Các lệnh kiểm tra có thể cần dependency web, Go hoặc Docker tùy chế độ. Xem [các bước preflight và cách đọc SKIP](TASKS.md#đọc-đúng-kết-quả). Developer MCP cung cấp các tool tra cứu trong bảng bên dưới.

## Kết nối MCP qua stdio

Client khởi chạy tiến trình Node và giao tiếp bằng stdin/stdout. Thay cả hai chỗ `/absolute/path/webkit` bằng đường dẫn tuyệt đối đến cùng checkout. Chạy trực tiếp từ terminal sẽ khiến server chờ bản tin MCP. Đóng stdin để kết thúc.

Ví dụ cho client hỗ trợ cấu hình JSON với `mcpServers`.

```json
{
  "mcpServers": {
    "webkit-developer": {
      "command": "node",
      "args": [
        "/absolute/path/webkit/tools/webkit-plugin/bin/webkit-plugin.mjs",
        "developer-mcp",
        "--root",
        "/absolute/path/webkit"
      ]
    }
  }
}
```

Ví dụ cho client dùng cấu hình TOML của Codex.

```toml
[mcp_servers.webkit-developer]
command = "node"
args = ["/absolute/path/webkit/tools/webkit-plugin/bin/webkit-plugin.mjs", "developer-mcp", "--root", "/absolute/path/webkit"]
```

Các tool nhận chung `query`, `maxChars` và `offset`, đều tùy chọn. Gọi với `{}` để liệt kê. Ví dụ yêu cầu agent dùng `webkit_context` với `{"query":"directory,permissions","maxChars":2500}` rồi gọi `webkit_sdk_lookup` với `{"query":"DirectoryMemberships"}`. Đọc phần `content` kiểu text. Khi có `isError`, kiểm tra tên hoặc checkout trước khi thử lại.

| Tool | Lệnh tương ứng | Nguồn và giới hạn |
|---|---|---|
| `webkit_context` | `context` | [Hướng dẫn theo nhiệm vụ](INDEX.md) |
| `webkit_sdk_lookup` | `sdk` | Khai báo type, hàm, method công khai trong [go/module](../../go/module/), ví dụ `Deps.Record`. Trích chữ ký theo dòng, không giải kiểu liên package. |
| `webkit_component_lookup` | `ui` | Component viết hoa trong TSX của components/templates được [index](../../web/packages/webkit-ui/src/index.ts) export qua `export *`. Hiển thị props tại nơi khai báo, không mở rộng kiểu kế thừa. |
| `webkit_capability_lookup` | `capabilities` | [Catalog SQL](../../contracts/core-api/catalog.yaml) và [profile](../../contracts/core-api/profiles.yaml). Quyền thực tế còn phụ thuộc approval và actor. |
| `webkit_api_lookup` | `api` | [OpenAPI lõi](../../api/core.openapi.yaml) và `plugins/<id>/api/<id>.openapi.yaml`. Tra operationId hoặc method kèm đường dẫn trong spec, giữ nguyên tham chiếu `$ref`. |
| `webkit_plugin_example` | `example` | [Ví dụ](examples/) gồm CRUD, giao việc, duyệt phiếu và báo cáo |
| `webkit_architecture_lookup` | `architecture` | `overview` hoặc từ khóa trong tiêu đề [quyết định](../DECISIONS.md) |

## Phạm vi truy cập và kiểm chứng

- Chỉ chạy công cụ từ checkout tin cậy. Tool không nhận đường dẫn, SQL hay lệnh shell từ client. Kết quả có thể chứa đoạn mã nội bộ. Chọn client và model được phép đọc mã nguồn. Xem dữ liệu lấy từ repo là tài liệu tham khảo.
- [MCP nghiệp vụ](../en/guides/mcp.md) dùng HTTP và quyền người dùng. Developer MCP chạy local, không mở cổng, không gọi API nghiệp vụ và không truy vấn DB. Không đưa token vào cấu hình này.
- Nếu thiếu module, chạy lại lệnh cài ở trên trong đúng checkout. Kiểm tra `--root` khi thiếu nguồn. Tránh thêm log vào stdout của server.
- Chạy `node --test tools/webkit-plugin/test/context.test.mjs` để kiểm tra lệnh tra cứu, phân trang và client MCP thật. Chạy `npm --prefix tools/webkit-plugin test` cho bộ test CLI, gồm các lệnh phát triển plugin và fixture. Khi thêm một chủ đề, cập nhật [registry dùng chung](../../tools/webkit-plugin/lib/context.mjs) và [bảng tra](INDEX.md).
