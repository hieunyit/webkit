# @hieunyit/webkit-ui

[English](https://github.com/hieunyit/webkit/blob/master/web/packages/webkit-ui/README.md) · **Tiếng Việt**

Component giao diện (Radix + Tailwind), template trang, form và design token. Dùng cho mọi màn hình của app và plugin để giao diện và trạng thái lỗi nhất quán.

> **Chưa publish.** Gói này chưa có trên registry nào ([quy trình phát hành](https://github.com/hieunyit/webkit/blob/master/docs/vi/RELEASING.md)). Hiện dùng trong workspace `web/` của repo, hoặc qua `create-webkit-app --webkit-path <checkout>` (dependency `file:`).

## Dùng trong repo

Trong workspace `web/`, gói được nối sẵn. Cài và build:

```sh
cd web
npm ci
npm run build:libs
```

Import từ tên gói `@hieunyit/webkit-ui`. Chỉ có điểm vào `.` và `./styles.css`; đừng import sâu vào `src/`.

Peer dependencies: `react` và `react-dom` (`^18.3.0 || ^19.0.0`).

## Cấu hình CSS

```css
@import '@hieunyit/webkit-ui/styles.css';
@tailwind base;
@tailwind components;
@tailwind utilities;
```

Tailwind của app phải dùng preset [web/tailwind.preset.js](https://github.com/hieunyit/webkit/blob/master/web/tailwind.preset.js) và quét mã nguồn của `webkit-ui` và `webkit-app` (`node_modules/@hieunyit/webkit-{ui,app}/src/**`), nếu không component thiếu class.

## Export chính

| Nhóm | Export tiêu biểu | Tham chiếu |
|---|---|---|
| Trang và bố cục | `ListPage`, `DetailPage`, `FormPage`, `FormDialog`, `HubPage`, `Wizard`, `SettingsLayout`, `PageHeader` | [ui-layout](https://github.com/hieunyit/webkit/blob/master/docs/vi/reference/web/ui-layout.md) |
| Dữ liệu | `DataTable`, `Table`, `DataRegion`, `EmptyState`, `ErrorState`, `Badge`, `Card` | [ui-data](https://github.com/hieunyit/webkit/blob/master/docs/vi/reference/web/ui-data.md) |
| Form | `Button`, `Input`, `Select`, `FormField`, `useWebkitForm`, `useConflict412`, `SchemaForm`, `UploadField` | [ui-forms](https://github.com/hieunyit/webkit/blob/master/docs/vi/reference/web/ui-forms.md) |
| Phản hồi và token | `Dialog`, `ConfirmDialog`, `useToast`, `Tabs`, `DropdownMenu`, `Tooltip`, `WEBKIT_TOKENS`, `cn` | [ui-feedback](https://github.com/hieunyit/webkit/blob/master/docs/vi/reference/web/ui-feedback.md) |

## Ví dụ

```tsx
import { useState } from 'react';
import { Badge, Button, ListPage } from '@hieunyit/webkit-ui';

type Server = { id: string; name: string; status: string };

export function ServerList({ rows, loading }: { rows: Server[]; loading: boolean }) {
  const [q, setQ] = useState('');
  return (
    <ListPage<Server>
      title="Máy chủ"
      searchValue={q}
      onSearchChange={setQ}
      clientSide
      primaryAction={<Button>Thêm máy chủ</Button>}
      tableProps={{
        tableId: 'example.servers',
        data: rows,
        isLoading: loading,
        columns: [
          { accessorKey: 'name', header: 'Tên' },
          {
            accessorKey: 'status',
            header: 'Trạng thái',
            cell: ({ row }) => <Badge variant="success">{row.original.status}</Badge>,
          },
        ],
      }}
    />
  );
}
```

## Xem thêm

- Storybook: `cd web && npm run storybook` (cổng 6006)
- [Chỉ mục tham chiếu web](https://github.com/hieunyit/webkit/blob/master/docs/vi/reference/web/README.md)
- Danh sách export đầy đủ: [web/api-surface/webkit-ui.api.txt](https://github.com/hieunyit/webkit/blob/master/web/api-surface/webkit-ui.api.txt)

Giấy phép MIT.
