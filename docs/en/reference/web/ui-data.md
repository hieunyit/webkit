# webkit-ui: displaying data

Source: [DataTable.tsx](../../../../web/packages/webkit-ui/src/components/DataTable.tsx), [DataStates.tsx](../../../../web/packages/webkit-ui/src/components/DataStates.tsx), [primitives.tsx](../../../../web/packages/webkit-ui/src/components/primitives.tsx). Story: [DataTable](../../../../web/packages/webkit-ui/src/stories/DataTable.stories.tsx).

## `DataTable`

A table with sorting, keyset pagination, row selection, bulk actions, hiding/reordering/pinning of columns, and inline editing. For a static table of a few rows, use `Table`.

Every row must have `id: string`. `tableId` must be stable: the column layout is saved under it.

| Prop | Default | Meaning |
|---|---|---|
| `tableId`, `data`, `columns` | required | `columns` is TanStack Table's `ColumnDef` |
| `isLoading`, `error`, `isForbidden`, `requiredPermission`, `scope` | | States; a 403 `permission_denied` error also shows the forbidden state |
| `filtered`, `onClearFilters`, `onCreate`, `createLabel`, `emptyTitle`, `emptyDescription`, `onRetry` | | Empty and error states |
| `orderBy`, `onOrderByChange` | | `'name'` ascending, `'-name'` descending |
| `pageSize` | 50 | Offers 20, 50, 100, 200 when `onPageSizeChange` is set |
| `hasPrevPage`, `hasNextPage`, `onPrevPage`, `onNextPage` | | Keyset pagination ([`useUrlPagination`](webkit-app.md#url-state)) |
| `totalSize` | | Total rows that match the filter |
| `enableSelection` | `false` | Hold Shift to select a range; Esc clears |
| `bulkActions` | `[]` | `BulkAction<T>[]` |
| `selectionResetKey` | | Changing the value clears the selection (pass the filter) |
| `getRowLabel` | | The label for screen readers and bulk results |
| `onRowClick` | | |
| `onInlineEdit(row, columnId, value)` | | Double-click a cell with `meta.editable`; Enter or leaving the cell saves, Esc cancels; throwing keeps the editor open |
| `clientSide`, `searchValue` | `false` | Filters and sorts the loaded data; the search ignores accents |
| `enableCsvExport`, `onExportCsv` | `false` | Exports the loaded rows as CSV, or calls your function |
| `initialPrefs`, `onPrefsChange` | | Column layout (`TableColumnPrefs`: `visibility`, `order`, `sizing`, `pinning`) |
| `toolbarLeft`, `toolbarRight` | | Extra toolbar content |

`ColumnDef.meta` (`DataTableColumnMeta`): `editable`, `nowrap`, `defaultHidden`, `hideOnMobile` (hidden below 768px).

`BulkAction<T>`: `id`, `label`, `icon?`, `variant?`, `disabledReason?`, `supportsFilter?`, `onAction(rows, ctx)`. `ctx` is a `BulkActionContext<T>` with `selection` (`TableSelection<T>`: `{kind: 'ids', rows}` or `{kind: 'filter', count}`) and `clear()`. You normally do not write this by hand but use [`useBulkTable`](webkit-app.md#bulk-actions).

The layout is saved on the server when the user is signed in, with a `localStorage` cache. `layoutToPrefs(layout, ids)` and `prefsToLayout(prefs, ids)` convert between the two forms.

```tsx
import { DataTable } from '@hieunyit/webkit-ui';

type User = { id: string; name: string; status: string };

export function Users({ rows, error, onRetry }: { rows: User[]; error?: unknown; onRetry: () => void }) {
  return (
    <DataTable<User>
      tableId="example.users"
      data={rows}
      error={error}
      onRetry={onRetry}
      columns={[
        { id: 'name', accessorKey: 'name', header: 'Name' },
        { id: 'status', accessorKey: 'status', header: 'Status', meta: { nowrap: true } },
      ]}
    />
  );
}
```

`BulkActionBar` (`count`, `actions`, `onClear`, `countLabel?`, `className?`) is the action bar on its own; it is hidden when `count` ≤ 0. Each `BulkActionBarAction`: `id`, `label`, `icon?`, `variant?`, `disabledReason?`, `onClick`.

## `Table`

`Table`, `TableHeader`, `TableBody`, `TableRow` (`selected?`), `TableHead`, `TableCell`: HTML elements with styling.

## Data states

| Component | Props |
|---|---|
| `DataRegion` | `isLoading`, `error?`, `isForbidden?`, `requiredPermission?`, `scope?`, `isEmpty?`, `filtered?`, `onRetry?`, `onCreate?`, `createLabel?`, `onClearFilters?`, `emptyTitle?`, `emptyDescription?`, `compact?`, `children` |
| `LoadingState` | `rows?` (5) |
| `EmptyState` | `filtered?`, `title?`, `description?`, `createLabel?`, `onCreate?`, `onClearFilters?`, `compact?` |
| `ErrorState` | `error`, `title?`, `onRetry?`, `compact?`. Translated by `code`, with the English `detail` as secondary text and the request id |
| `ForbiddenState` | `requiredPermission?`, `scope?` |
| `HiddenCountNote` | `count?`, `className?`. Shown only when `count` > 0 |

`DataRegion` picks one, in this order: forbidden, loading, error, empty, then `children`.

```tsx
import { DataRegion } from '@hieunyit/webkit-ui';

export function Panel({ items, loading, error }: { items: string[]; loading: boolean; error?: unknown }) {
  return (
    <DataRegion isLoading={loading} error={error} isEmpty={items.length === 0}>
      <ul>{items.map((i) => <li key={i}>{i}</li>)}</ul>
    </DataRegion>
  );
}
```

## Displaying values

| Component | Props and behavior |
|---|---|
| `Badge` | `variant` `default`\|`primary`\|`success`\|`warning`\|`danger`; `dot?` |
| `StatusDot` | `tone` `success`\|`primary`\|`warning`\|`danger`\|`muted` (default); type `StatusDotTone` |
| `EnvBadge` | `env`: `prod`/`production`, `staging`/`stg`, anything else counts as `dev` (`TierEnvironment`) |
| `PluginStateBadge` | `state` (`PluginState`, all values in `PLUGIN_STATES`), `label`, `title?` |
| `Avatar` | `name`, `email`, `size?`: initials on a colour that stays the same per person |
| `CopyableValue` | `value`; click to copy, does not trigger `onRowClick`. A UUID shows its first 8 characters; `full` shows all of it, `iconOnly` (with `label?`) only the button. In a table, give an id column `meta: { defaultHidden: true }` |
| `RelativeTime` | `value`, `timeZone?`, `locale?`; an empty value shows `—` |
| `SafeExternalLink` | `href`; anything but `http`/`https` renders as plain text. Check separately with `isSafeHttpUrl` |
| `Card`, `CardHeader` (`bordered?`), `CardTitle` (`h2`), `CardDescription`, `CardContent`, `CardFooter` | Content block |
| `Skeleton`, `Separator` | Placeholder, divider |
| `Alert` | `variant` `default`\|`info`\|`success`\|`warning`\|`danger`; `warning`/`danger` have `role="alert"` |

```tsx
import { Alert, Badge, Card, CardContent, CardHeader, CardTitle, CopyableValue, EnvBadge, RelativeTime, SafeExternalLink } from '@hieunyit/webkit-ui';

export function Summary() {
  return (
    <Card>
      <CardHeader bordered>
        <CardTitle>pg-main-01</CardTitle>
      </CardHeader>
      <CardContent>
        <EnvBadge env="prod" /> <Badge variant="success" dot>active</Badge>
        <CopyableValue value="0192f1a0" />
        <RelativeTime value="2026-01-02T03:04:05Z" />
        <SafeExternalLink href="https://example.test">Documentation</SafeExternalLink>
        <Alert variant="warning">Expires soon.</Alert>
      </CardContent>
    </Card>
  );
}
```

## Props types

`DataTableProps`, `BulkActionBarProps`, `DataRegionProps`, `EmptyStateProps`, `ErrorStateProps`, `ForbiddenStateProps`, `HiddenCountNoteProps`, `BadgeProps`, `PluginStateBadgeProps`.
