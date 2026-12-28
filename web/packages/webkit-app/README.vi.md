# @hieunyit/webkit-app

[English](https://github.com/hieunyit/webkit/blob/master/web/packages/webkit-app/README.md) · **Tiếng Việt**

Lớp ứng dụng: `createApp` (provider, router, shell), trang lỗi, URL state, thao tác hàng loạt và import/export. Ứng dụng webkit nào cũng bắt đầu từ `createApp`.

> **Chưa publish.** Gói này chưa có trên registry nào ([quy trình phát hành](https://github.com/hieunyit/webkit/blob/master/docs/vi/RELEASING.md)). Hiện dùng trong workspace `web/` của repo, hoặc qua `create-webkit-app --webkit-path <checkout>` (dependency `file:`).

## Dùng trong repo

Trong workspace `web/`, gói được nối sẵn. Cài và build:

```sh
cd web
npm ci
npm run build:libs
```

Import từ tên gói `@hieunyit/webkit-app`. Chỉ có điểm vào `.`; đừng import sâu vào `src/`.

Peer dependencies: `react` và `react-dom` (`^18.3.0 || ^19.0.0`). Cấu hình CSS xem [webkit-ui](https://github.com/hieunyit/webkit/blob/master/web/packages/webkit-ui/README.vi.md#cấu-hình-css).

## Export chính

| Nhóm | Export tiêu biểu |
|---|---|
| Khởi tạo | `createApp`, `AppShell`, `GlobalSearchModal` |
| Trang lỗi | `ForbiddenPage`, `NotFoundPage`, `ServerErrorPage`, `OfflinePage`, `MaintenancePage`, `SessionExpiredPage` |
| URL và phân trang | `useUrlState`, `useUrlPagination`, `useScopeUrlSync`, `PAGE_SIZE_FIELD` |
| Hàng loạt | `useBulkTable` |
| Import/export | `ImportWizard`, `ExportDialog`, `downloadListCsv`, `parseCsv` |
| Báo lỗi | `installGlobalErrorReporting`, `useOnlineStatus` |

Tham chiếu: [webkit-app](https://github.com/hieunyit/webkit/blob/master/docs/vi/reference/web/webkit-app.md).

## Ví dụ

```tsx
import { createApp } from '@hieunyit/webkit-app';
import { defineModule } from '@hieunyit/webkit-core';
import '@hieunyit/webkit-ui/styles.css';

const hello = defineModule({
  id: 'hello',
  routes: [{ path: '/hello', page: async () => ({ default: () => <h1>Hello</h1> }), permission: 'hello:read' }],
  nav: [{ section: 'main', label: 'Hello', to: '/hello', permission: 'hello:read' }],
});

createApp({ modules: [hello], brand: { name: 'Acme', primaryColor: '#2563eb' } }).mount('#root');
```

App gọi API ở `/api/v1` cùng origin. Chạy với server thật: [getting-started](https://github.com/hieunyit/webkit/blob/master/docs/vi/getting-started.md).

## Xem thêm

- [Chỉ mục tham chiếu web](https://github.com/hieunyit/webkit/blob/master/docs/vi/reference/web/README.md)
- [App demo](https://github.com/hieunyit/webkit/blob/master/web/apps/demo/src/main.tsx)
- Danh sách export đầy đủ: [web/api-surface/webkit-app.api.txt](https://github.com/hieunyit/webkit/blob/master/web/api-surface/webkit-app.api.txt)

Giấy phép MIT.
