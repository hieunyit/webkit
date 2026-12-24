# @hieunyit/webkit-app

App shell quản trị: định tuyến, các trang lõi (IAM, RBAC, audit, hệ thống) và registry module.

> **Chưa publish.** Gói này chưa có trên registry nào ([quy trình phát hành](https://github.com/hieunyit/webkit/blob/master/docs/RELEASING.md)). Hiện dùng trong workspace `web/` của repo, hoặc qua `create-webkit-app --webkit-path <checkout>` (dependency `file:`).

## Export chính

- `createApp(options)`: dựng ứng dụng từ danh sách module.
- `AppShell`, tìm kiếm toàn cục, trang lỗi.
- Nhập/xuất dữ liệu (`ImportWizard`, `ExportDialog`), `useBulkTable`, trạng thái bộ lọc trên URL.

Danh sách đầy đủ: `src/index.ts` trong gói.

## Peer dependencies

`react` và `react-dom` (`^18.3.0 || ^19.0.0`).

Xem [hướng dẫn viết module](https://github.com/hieunyit/webkit/blob/master/docs/guides/module-authoring.md).

Giấy phép MIT.
