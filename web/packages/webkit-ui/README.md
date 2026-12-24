# @hieunyit/webkit-ui

Component giao diện (Radix + Tailwind), design token và primitive cho form.

> **Chưa publish.** Gói này chưa có trên registry nào ([quy trình phát hành](https://github.com/hieunyit/webkit/blob/master/docs/RELEASING.md)). Hiện dùng trong workspace `web/` của repo, hoặc qua `create-webkit-app --webkit-path <checkout>` (dependency `file:`).

## Export chính

- Bảng (`DataTable`, `Table`, `BulkActionBar`), form (`Form`, `FormField`, `SchemaForm`), hộp thoại, tab, menu, toast, tooltip.
- Trạng thái dữ liệu (`DataStates`, `HiddenCountNote`, `Conflict412Dialog`) và template trang.
- CSS token: `import '@hieunyit/webkit-ui/styles.css'`.

Danh sách đầy đủ: `src/index.ts` trong gói.

## Peer dependencies

`react` và `react-dom` (`^18.3.0 || ^19.0.0`).

Tailwind của ứng dụng phải quét `node_modules/@hieunyit/webkit-{ui,app}/src/**` để sinh đủ class.

Giấy phép MIT.
