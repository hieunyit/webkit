# @hieunyit/webkit-core

Phần lõi không có giao diện của frontend webkit: client API, phiên đăng nhập, quyền, i18n, tuỳ chọn người dùng và kiểu dùng chung.

> **Chưa publish.** Gói này chưa có trên registry nào ([quy trình phát hành](https://github.com/hieunyit/webkit/blob/master/docs/RELEASING.md)). Hiện dùng trong workspace `web/` của repo, hoặc qua `create-webkit-app --webkit-path <checkout>` (dependency `file:`).

## Export chính

- Client API có kiểu (`paths`, `components`, `operations` sinh từ OpenAPI), schema zod cho form, xử lý lỗi `problem+json`.
- `AuthContext`, `PermissionContext`, i18n, theme.
- `defineModule`, plugin và slot (`SlotRegistry`, `PluginBoundary`, `PluginScope`).
- Tuỳ chọn người dùng, bố cục bảng, thao tác hàng loạt.

Danh sách đầy đủ: `src/index.ts` trong gói.

## Peer dependencies

`react` và `react-dom` (`^18.3.0 || ^19.0.0`).

Giấy phép MIT.
