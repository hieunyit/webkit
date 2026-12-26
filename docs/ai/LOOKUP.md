# Tra cứu trực tiếp, không cần đọc cả repo

Có thể dùng [Context CLI hoặc Developer MCP](DEVELOPER-MCP.md) để tra cứu tự động. Các lệnh dưới đây là cách tra thủ công.

Chạy **một** nhóm lệnh liên quan từ gốc repo với Node và ripgrep. Thay tên mẫu bằng symbol đang dùng. Các kết quả lấy từ checkout hiện tại để tránh duy trì thêm bản sao SDK, component, capability và lệnh trong tài liệu.

## Nhanh nhất: CLI đọc nguồn

```sh
wk=tools/webkit-plugin/bin/webkit-plugin.mjs
node "$wk" sdk describe Write            # chữ ký go/module
node "$wk" ui describe FormDialog        # props webkit-ui
node "$wk" api 'GET /me/permissions'     # operation OpenAPI
node "$wk" capabilities iam.directory    # bundle, view, function
node "$wk" example approval              # ví dụ đầu cuối
node "$wk" context frontend-list,i18n    # trang hướng dẫn
```

Kết quả dài được phân trang: `--max-chars` (tối đa 16000) và `--offset`. Cần `npm ci --prefix tools/webkit-plugin`.

## Export của webkit-core, webkit-app, testkit

`ui` chỉ tra `webkit-ui`. Gói khác đọc trực tiếp:

```sh
cat web/packages/webkit-core/src/index.ts
cat web/packages/webkit-app/src/index.ts
```

## Capability

Đọc riêng một entry trong [catalog sinh sẵn](../../tools/webkit-plugin/capability-catalog.json). Khi cần biết bundle thuộc phiên bản profile nào, đối chiếu [profiles.yaml](../../contracts/core-api/profiles.yaml).

```sh
node -p "JSON.stringify(require('./tools/webkit-plugin/capability-catalog.json').core_read.users_directory)"
rg -n -A3 'id: iam.directory' contracts/core-api/profiles.yaml
```

## SDK Go

```sh
rg -n -A9 '^type DirectoryUsers interface' go/module/directory.go
rg -n '^func .*LoadUsers|^func .*UserNames' go/module/directory.go
```

## Props React và trang mẫu

```sh
rg -n -A16 'interface FormDialogProps' web/packages/webkit-ui/src/templates/PageTemplates.tsx
rg -l '<FormDialog' plugins/inventory/frontend/pages
```

## Lệnh CLI và scripts

```sh
node tools/webkit-plugin/bin/webkit-plugin.mjs --help
node -p "Object.keys(require('./web/package.json').scripts).join(' ')"
```

## Khi giao việc cho agent khác

Gửi mục tiêu, đường dẫn được sửa, nguồn hợp đồng, ca nghiệm thu và lệnh test. Ví dụ giao phần người phụ trách cho agent backend.

> Thêm kiểm tra người phụ trách khi sửa phiếu. Chỉ sửa backend và test của plugin phiếu. Đọc [Directory](backend/directory.md) và [quyền](backend/permissions.md). Kiểm tra UUID lạ, người ngoài scope, quyền bị thu hồi và cập nhật hợp lệ. Giữ nguyên API. Báo package đã test và ca bị skip.

Nếu chưa đủ thông tin, đọc implementation gần nhất và test tương ứng. Tránh gửi token, payload thực hoặc log chứa thông tin người dùng vào ngữ cảnh.
