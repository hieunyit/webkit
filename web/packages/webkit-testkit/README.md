# @hieunyit/webkit-testkit

Công cụ test frontend cho module viết trên `@hieunyit/webkit-app`.

> **Chưa publish.** Gói này chưa có trên registry nào ([quy trình phát hành](https://github.com/hieunyit/webkit/blob/master/docs/RELEASING.md)). Hiện dùng trong workspace `web/` của repo, hoặc qua `create-webkit-app --webkit-path <checkout>` (dependency `file:`).

## Export chính

- `renderModule(mod, options)`: render module trong app shell thật với phiên đã đăng nhập, quyền và API giả.
- `mockApi(routes)`, `jsonResponse(body, status)`: API giả theo đường dẫn.
- `checkRoutePermissions`: kiểm quyền theo khai báo route của module.

Danh sách đầy đủ: `src/index.tsx` trong gói.

## Peer dependencies

`react` và `react-dom` (`^18.3.0 || ^19.0.0`), `@testing-library/react` (`^16.1.0`).

Giấy phép MIT.
