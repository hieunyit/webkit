# @hieunyit/webkit-ui

**English** · [Tiếng Việt](https://github.com/hieunyit/webkit/blob/master/web/packages/webkit-ui/README.vi.md)

UI components (Radix + Tailwind), page templates, forms and design tokens. Use them for every screen of the app and its plugins so that the look and the error states stay consistent.

> **Not published yet.** This package is not on any registry ([release process](https://github.com/hieunyit/webkit/blob/master/docs/en/RELEASING.md)). For now use it inside the repository's `web/` workspace, or through `create-webkit-app --webkit-path <checkout>` (a `file:` dependency).

## Using it in the repository

The package is already linked inside the `web/` workspace. Install and build:

```sh
cd web
npm ci
npm run build:libs
```

Import from the package name `@hieunyit/webkit-ui`. The only entry points are `.` and `./styles.css`; do not import deep paths in `src/`.

Peer dependencies: `react` and `react-dom` (`^18.3.0 || ^19.0.0`).

## CSS setup

```css
@import '@hieunyit/webkit-ui/styles.css';
@tailwind base;
@tailwind components;
@tailwind utilities;
```

The app's Tailwind must use the preset [web/tailwind.preset.js](https://github.com/hieunyit/webkit/blob/master/web/tailwind.preset.js) and scan the source of `webkit-ui` and `webkit-app` (`node_modules/@hieunyit/webkit-{ui,app}/src/**`), otherwise components miss classes.

## Main exports

| Group | Typical exports | Reference |
|---|---|---|
| Pages and layout | `ListPage`, `DetailPage`, `FormPage`, `FormDialog`, `HubPage`, `Wizard`, `SettingsLayout`, `PageHeader` | [ui-layout](https://github.com/hieunyit/webkit/blob/master/docs/en/reference/web/ui-layout.md) |
| Data | `DataTable`, `Table`, `DataRegion`, `EmptyState`, `ErrorState`, `Badge`, `Card` | [ui-data](https://github.com/hieunyit/webkit/blob/master/docs/en/reference/web/ui-data.md) |
| Forms | `Button`, `Input`, `Select`, `FormField`, `useWebkitForm`, `useConflict412`, `SchemaForm`, `UploadField` | [ui-forms](https://github.com/hieunyit/webkit/blob/master/docs/en/reference/web/ui-forms.md) |
| Feedback and tokens | `Dialog`, `ConfirmDialog`, `useToast`, `Tabs`, `DropdownMenu`, `Tooltip`, `WEBKIT_TOKENS`, `cn` | [ui-feedback](https://github.com/hieunyit/webkit/blob/master/docs/en/reference/web/ui-feedback.md) |

## Example

```tsx
import { useState } from 'react';
import { Badge, Button, ListPage } from '@hieunyit/webkit-ui';

type Server = { id: string; name: string; status: string };

export function ServerList({ rows, loading }: { rows: Server[]; loading: boolean }) {
  const [q, setQ] = useState('');
  return (
    <ListPage<Server>
      title="Servers"
      searchValue={q}
      onSearchChange={setQ}
      clientSide
      primaryAction={<Button>Add server</Button>}
      tableProps={{
        tableId: 'example.servers',
        data: rows,
        isLoading: loading,
        columns: [
          { accessorKey: 'name', header: 'Name' },
          {
            accessorKey: 'status',
            header: 'Status',
            cell: ({ row }) => <Badge variant="success">{row.original.status}</Badge>,
          },
        ],
      }}
    />
  );
}
```

## See also

- Storybook: `cd web && npm run storybook` (port 6006)
- [Web reference index](https://github.com/hieunyit/webkit/blob/master/docs/en/reference/web/README.md)
- Full list of exports: [web/api-surface/webkit-ui.api.txt](https://github.com/hieunyit/webkit/blob/master/web/api-surface/webkit-ui.api.txt)

MIT license.
