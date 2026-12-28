# Kiểm tra trước khi bàn giao

## Luật cứng hay vấp

| Đừng | Hãy |
|---|---|
| Đoán chữ ký, props, tên capability | [Tra cứu](LOOKUP.md) trong checkout |
| Gọi `fetch`, import plugin khác, JOIN `core.*` trong plugin | Client typed, service/slot, SDK hoặc view được cấp |
| Sửa `manifest.go`, `plugins_gen.*`, `plugins.lock` bằng tay | Sửa `plugin.yaml` rồi `webkit-plugin sync` |
| Sửa migration đã phát hành (kể cả thêm một dòng) | Tạo migration mới với timestamp lớn hơn file cuối cùng |
| Sửa tay mã sinh: `store/*.sql.go` của sqlc, `oapi`, `schema.d.ts`, `schema.zod.ts` | Sửa query/spec nguồn rồi chạy generator. sqlc: `docker run --rm -v "$PWD":/src -w /src/<thư mục có sqlc.yaml> sqlc/sqlc:1.27.0 generate`. Chỉ commit file sinh thuộc thay đổi của mình |
| Sửa `api/*.openapi.yaml` mà không ghi lại | Thêm mục `x-changelog`, chạy `make gen-api` và `npm --prefix web run gen:api` |
| Sửa `web/packages/*` mà không có changeset | Thêm `web/.changeset/<tên>.md` |
| Viết message lỗi API bằng tiếng Việt | Message tiếng Anh, `code` ổn định; UI dịch theo `code` |
| Log khoá tuỳ ý | Dùng khoá trong allowlist `go/internal/platform/log/log.go` (`DefaultAllowedKeys`), không thì giá trị thành `[FILTERED]` ở production |
| `sleep`, retry để test xanh | Chờ điều kiện cụ thể; tìm nguyên nhân flaky |
| Nới scanner (gitleaks, gosec, osv, govulncheck, `npm audit`): allowlist, `\|\| true`, `continue-on-error` | Sửa nguồn lỗi hoặc nâng dependency; cần nới thì hỏi người duyệt |
| Nâng plugin lên trusted hay thêm grant để qua lỗi quyền | Khai báo đúng capability, phân biệt thiếu grant, chưa duyệt và thiếu quyền người dùng |
| Chép nguyên plugin Inventory | `webkit-plugin new <id> --crud`, tra Inventory theo từng chức năng ([plugins/AGENTS.md](../../plugins/AGENTS.md)) |
| Ghi CHANGELOG ở cuối file hay mục phiên bản cũ | Ghi dưới `## [Unreleased]`, viết tiếng Anh trong mục `### Added` / `### Changed` / `### Fixed` / `### Breaking` / `### Migration notes` |
| Gọi `make gen` | Không có target này; xem [lệnh theo phạm vi](TASKS.md) |

## Vì sao có các luật này

- Migration đã phát hành đã chạy ở nơi khác; sửa nó làm DB các môi trường lệch nhau.
- Mã sinh bị ghi đè ở lần sinh sau, và gate so file sinh với nguồn.
- `code` ổn định là thứ client rẽ nhánh và dịch; message có thể đổi.
- Scanner nới ra thì lỗi sau cùng loại cũng lọt.

Test Go cần DB chạy với Postgres test riêng: đặt `WEBKIT_TEST_DB` (`WEBKIT_TEST_DB_URL` là bí danh cũ, chỉ dùng khi biến chuẩn trống). Test thiếu DB thì skip, dùng `go test -v` để thấy.

## Bằng chứng theo loại thay đổi

Chỉ dùng các mục liên quan đến thay đổi. Đối chiếu [quy ước dự án](../vi/CONVENTIONS.md) nếu cần chi tiết.

| Thay đổi | Bằng chứng nên có |
|---|---|
| Hợp đồng HTTP | Spec nguồn, handler, client và test thống nhất cả status lỗi. Giữ tương thích với client hiện tại. |
| Quyền | Kiểm route ở server và scope của từng bản ghi, kể cả tìm kiếm, batch, export và báo cáo. Thử ID hợp lệ thuộc scope khác. Ẩn nút chỉ là phần UI. |
| Ghi dữ liệu | Kiểm xung đột phiên bản khi API dùng ETag. Ghi audit nghiệp vụ trong transaction. Thử rollback và kiểm tra không còn tác dụng phụ ngoài ý muốn. |
| Dữ liệu cá nhân | Chỉ trả trường cần thiết. Tránh đưa token, bí mật hoặc payload nhạy cảm vào log, audit, fixture và output agent. Kiểm nghĩa vụ export/xóa khi lưu PII. |
| SQL | Bind giá trị, giới hạn trường sort bằng danh sách cho phép. Dùng migration mới khi đổi schema đã phát hành. Đo truy vấn dưới đúng role. |
| Capability | Review diff quyền sau sync. Không nâng plugin lên trusted để xử lý lỗi quyền. Phân biệt thiếu grant, chưa duyệt và thiếu quyền người dùng. |
| UI | Dùng component chung, vi/en, kiểm bàn phím, trạng thái chờ, lỗi, rỗng và biến thể sáng/tối có liên quan. |

Khi sửa tài liệu, kiểm tra liên kết tương đối từ chính tệp Markdown. Đối chiếu tên method, props và cờ CLI với [nguồn đang chạy](LOOKUP.md). Ghi rõ đâu là ví dụ nghiệp vụ giả định.
