# @hieunyit/webkit-core

[English](https://github.com/hieunyit/webkit/blob/master/web/packages/webkit-core/README.md) · **Tiếng Việt**

Phần lõi không có giao diện của frontend webkit: client API, phiên đăng nhập, quyền, module, i18n và tuỳ chọn người dùng. Cần nó khi viết bất kỳ màn hình nào gọi API webkit.

> **Chưa publish.** Gói này chưa có trên registry nào ([quy trình phát hành](https://github.com/hieunyit/webkit/blob/master/docs/vi/RELEASING.md)). Hiện dùng trong workspace `web/` của repo, hoặc qua `create-webkit-app --webkit-path <checkout>` (dependency `file:`).

## Dùng trong repo

Trong workspace `web/`, gói được nối sẵn. Cài và build:

```sh
cd web
npm ci
npm run build:libs
```

Import từ tên gói `@hieunyit/webkit-core`. Chỉ có điểm vào `.`; đừng import sâu vào `src/`.

Peer dependencies: `react` và `react-dom` (`^18.3.0 || ^19.0.0`).

## Export chính

| Nhóm | Export tiêu biểu | Tham chiếu |
|---|---|---|
| API và lỗi | `createApiClient`, `createTypedClient`, `ApiError`, `describeError`, kiểu `paths`, schema zod | [core-api](https://github.com/hieunyit/webkit/blob/master/docs/vi/reference/web/core-api.md) |
| Phiên, quyền, theme, i18n, tuỳ chọn | `useAuth`, `usePermission`, `Can`, `useTheme`, `formatDateTime`, `usePreferenceActions` | [core-session](https://github.com/hieunyit/webkit/blob/master/docs/vi/reference/web/core-session.md) |
| Module, plugin, slot, bulk | `defineModule`, `loadPlugins`, `Slot`, `defineBulkAction`, `batchItems` | [core-modules](https://github.com/hieunyit/webkit/blob/master/docs/vi/reference/web/core-modules.md) |

## Ví dụ

Một module một trang, đọc danh sách nhóm với client của phiên. Quyền trên route chỉ điều khiển giao diện; server vẫn kiểm.

```tsx
import { useEffect, useState } from 'react';
import { defineModule, describeError, useAuth } from '@hieunyit/webkit-core';

function GroupsPage() {
  const { api } = useAuth();
  const [names, setNames] = useState<string[]>([]);
  const [error, setError] = useState('');

  useEffect(() => {
    api
      .GET('/groups')
      .then((page) => setNames(page.items.map((g) => g.name)))
      .catch((err: unknown) => setError(describeError(err, (key) => key).message));
  }, [api]);

  if (error) return <p role="alert">{error}</p>;
  return <ul>{names.map((n) => <li key={n}>{n}</li>)}</ul>;
}

export default defineModule({
  id: 'group_names',
  routes: [{ path: '/group-names', page: async () => ({ default: GroupsPage }), permission: 'group:read' }],
});
```

## Xem thêm

- [Chỉ mục tham chiếu web](https://github.com/hieunyit/webkit/blob/master/docs/vi/reference/web/README.md)
- [API công khai](https://github.com/hieunyit/webkit/blob/master/docs/vi/guides/public-api.md)
- Danh sách export đầy đủ: [web/api-surface/webkit-core.api.txt](https://github.com/hieunyit/webkit/blob/master/web/api-surface/webkit-core.api.txt)

Giấy phép MIT.
