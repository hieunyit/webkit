# @hieunyit/webkit-testkit

[English](https://github.com/hieunyit/webkit/blob/master/web/packages/webkit-testkit/README.md) · **Tiếng Việt**

Bộ công cụ test frontend: render một module trong app shell thật với quyền và API giả, và kiểm mọi route bị chặn khi thiếu quyền. Chỉ dùng trong test. Nó không thay test quyền phía server.

> **Chưa publish.** Gói này chưa có trên registry nào ([quy trình phát hành](https://github.com/hieunyit/webkit/blob/master/docs/vi/RELEASING.md)). Hiện dùng trong workspace `web/` của repo, hoặc qua `create-webkit-app --webkit-path <checkout>` (dependency `file:`).

## Dùng trong repo

Trong workspace `web/`, gói được nối sẵn. Cài và build:

```sh
cd web
npm ci
npm run build:libs
```

Import từ tên gói `@hieunyit/webkit-testkit`. Chỉ có điểm vào `.`; đừng import sâu vào `src/`.

Peer dependencies: `react`, `react-dom` (`^18.3.0 || ^19.0.0`), `@testing-library/react` (`^16.1.0`). Môi trường test cần DOM (repo dùng Vitest + jsdom).

## Export

| Export | Việc |
|---|---|
| `renderModule` | Render module với quyền và API giả |
| `checkRoutePermissions` | Kiểm 403 của mọi route |
| `mockApi`, `jsonResponse` | `fetch` giả và response giả |
| Kiểu | `MockRoutes`, `MockHandler`, `MockApi`, `RenderModuleOptions`, `RenderModuleResult`, `RoutePermissionCheck` |

Tham chiếu: [webkit-testkit](https://github.com/hieunyit/webkit/blob/master/docs/vi/reference/web/webkit-testkit.md).

## Ví dụ

```tsx
import { expect, it } from 'vitest';
import { screen } from '@testing-library/react';
import { defineModule } from '@hieunyit/webkit-core';
import { renderModule } from '@hieunyit/webkit-testkit';

const notes = defineModule({
  id: 'notes',
  routes: [{ path: '/notes', page: async () => ({ default: () => <h1>Ghi chú</h1> }), permission: 'note:read' }],
});

it('denies the page without permission', async () => {
  renderModule(notes, { path: '/notes' });
  expect(await screen.findByTestId('wk-page-403')).toBeDefined();
});
```

Chạy trong repo: `cd web && npm test -- <đường dẫn file>`.

## Xem thêm

- [Test thật của plugin inventory](https://github.com/hieunyit/webkit/blob/master/web/apps/demo/src/inventory.testkit.test.tsx)
- Danh sách export đầy đủ: [web/api-surface/webkit-testkit.api.txt](https://github.com/hieunyit/webkit/blob/master/web/api-surface/webkit-testkit.api.txt)

Giấy phép MIT.
