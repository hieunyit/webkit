# webkit-ui: hiển thị dữ liệu

Nguồn: [DataTable.tsx](../../../../web/packages/webkit-ui/src/components/DataTable.tsx), [DataStates.tsx](../../../../web/packages/webkit-ui/src/components/DataStates.tsx), [primitives.tsx](../../../../web/packages/webkit-ui/src/components/primitives.tsx). Story: [DataTable](../../../../web/packages/webkit-ui/src/stories/DataTable.stories.tsx).

## `DataTable`

Bảng có sắp xếp, phân trang keyset, chọn dòng, thao tác hàng loạt, ẩn/sắp/ghim cột và sửa tại chỗ. Cho bảng tĩnh vài dòng, dùng `Table`.

Mỗi dòng phải có `id: string`. `tableId` phải ổn định: bố cục cột được lưu theo nó.

| Prop | Mặc định | Ý nghĩa |
|---|---|---|
| `tableId`, `data`, `columns` | bắt buộc | `columns` là `ColumnDef` của TanStack Table |
| `isLoading`, `error`, `isForbidden`, `requiredPermission`, `scope` | | Trạng thái; lỗi 403 `permission_denied` cũng hiện trạng thái cấm |
| `filtered`, `onClearFilters`, `onCreate`, `createLabel`, `emptyTitle`, `emptyDescription`, `onRetry` | | Trạng thái rỗng và lỗi |
| `orderBy`, `onOrderByChange` | | `'name'` tăng dần, `'-name'` giảm dần |
| `pageSize` | 50 | Chọn 20, 50, 100, 200 khi có `onPageSizeChange` |
| `hasPrevPage`, `hasNextPage`, `onPrevPage`, `onNextPage` | | Phân trang keyset ([`useUrlPagination`](webkit-app.md#url-state)) |
| `totalSize` | | Tổng số dòng khớp bộ lọc |
| `enableSelection` | `false` | Giữ Shift để chọn dải; Esc bỏ chọn |
| `bulkActions` | `[]` | `BulkAction<T>[]` |
| `selectionResetKey` | | Đổi giá trị thì bỏ chọn (truyền bộ lọc) |
| `getRowLabel` | | Nhãn đọc màn hình và kết quả bulk |
| `onRowClick` | | |
| `onInlineEdit(row, columnId, value)` | | Nhấp đúp ô có `meta.editable`; Enter hoặc rời ô thì lưu, Esc huỷ; ném lỗi thì giữ ô sửa |
| `clientSide`, `searchValue` | `false` | Lọc và sắp trên dữ liệu đã nạp; tìm không phân biệt dấu |
| `enableCsvExport`, `onExportCsv` | `false` | Xuất CSV các dòng đã nạp, hoặc gọi hàm của bạn |
| `initialPrefs`, `onPrefsChange` | | Bố cục cột (`TableColumnPrefs`: `visibility`, `order`, `sizing`, `pinning`) |
| `toolbarLeft`, `toolbarRight` | | Nội dung thêm trên thanh công cụ |

`ColumnDef.meta` (`DataTableColumnMeta`): `editable`, `nowrap`, `defaultHidden`, `hideOnMobile` (ẩn dưới 768px).

`BulkAction<T>`: `id`, `label`, `icon?`, `variant?`, `disabledReason?`, `supportsFilter?`, `onAction(rows, ctx)`. `ctx` là `BulkActionContext<T>` gồm `selection` (`TableSelection<T>`: `{kind: 'ids', rows}` hoặc `{kind: 'filter', count}`) và `clear()`. Thường bạn không viết tay mà dùng [`useBulkTable`](webkit-app.md#thao-tác-hàng-loạt).

Bố cục được lưu trên server khi đã đăng nhập, kèm cache `localStorage`. `layoutToPrefs(layout, ids)` và `prefsToLayout(prefs, ids)` đổi qua lại giữa hai dạng.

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
        { id: 'name', accessorKey: 'name', header: 'Tên' },
        { id: 'status', accessorKey: 'status', header: 'Trạng thái', meta: { nowrap: true } },
      ]}
    />
  );
}
```

`BulkActionBar` (`count`, `actions`, `onClear`, `countLabel?`, `className?`) là thanh thao tác dùng riêng; ẩn khi `count` ≤ 0. Mỗi `BulkActionBarAction`: `id`, `label`, `icon?`, `variant?`, `disabledReason?`, `onClick`.

## `Table`

`Table`, `TableHeader`, `TableBody`, `TableRow` (`selected?`), `TableHead`, `TableCell`: thẻ HTML có sẵn style.

## Trạng thái dữ liệu

| Component | Prop |
|---|---|
| `DataRegion` | `isLoading`, `error?`, `isForbidden?`, `requiredPermission?`, `scope?`, `isEmpty?`, `filtered?`, `onRetry?`, `onCreate?`, `createLabel?`, `onClearFilters?`, `emptyTitle?`, `emptyDescription?`, `compact?`, `children` |
| `LoadingState` | `rows?` (5) |
| `EmptyState` | `filtered?`, `title?`, `description?`, `createLabel?`, `onCreate?`, `onClearFilters?`, `compact?` |
| `ErrorState` | `error`, `title?`, `onRetry?`, `compact?`. Dịch theo `code`, hiện `detail` tiếng Anh phụ và request id |
| `ForbiddenState` | `requiredPermission?`, `scope?` |
| `HiddenCountNote` | `count?`, `className?`. Chỉ hiện khi `count` > 0 |

`DataRegion` chọn một theo thứ tự: cấm, đang tải, lỗi, rỗng, rồi `children`.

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

## Hiển thị giá trị

| Component | Prop và hành vi |
|---|---|
| `Badge` | `variant` `default`\|`primary`\|`success`\|`warning`\|`danger`; `dot?` |
| `StatusDot` | `tone` `success`\|`primary`\|`warning`\|`danger`\|`muted` (mặc định); kiểu `StatusDotTone` |
| `EnvBadge` | `env`: `prod`/`production`, `staging`/`stg`, còn lại coi là `dev` (`TierEnvironment`) |
| `PluginStateBadge` | `state` (`PluginState`, mọi giá trị ở `PLUGIN_STATES`), `label`, `title?` |
| `Avatar` | `name`, `email`, `size?`: chữ viết tắt trên nền màu cố định theo từng người |
| `CopyableValue` | `value`; bấm chép, không kích hoạt `onRowClick`. UUID chỉ hiện 8 ký tự đầu; `full` hiện đủ, `iconOnly` (kèm `label?`) chỉ hiện nút. Trong bảng, cột id đặt `meta: { defaultHidden: true }` |
| `RelativeTime` | `value`, `timeZone?`, `locale?`; rỗng hiện `—` |
| `SafeExternalLink` | `href`; không phải `http`/`https` thì chỉ vẽ chữ. Kiểm riêng bằng `isSafeHttpUrl` |
| `Card`, `CardHeader` (`bordered?`), `CardTitle` (`h2`), `CardDescription`, `CardContent`, `CardFooter` | Khối nội dung |
| `Skeleton`, `Separator` | Giữ chỗ, đường kẻ |
| `Alert` | `variant` `default`\|`info`\|`success`\|`warning`\|`danger`; `warning`/`danger` có `role="alert"` |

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
        <SafeExternalLink href="https://example.test">Tài liệu</SafeExternalLink>
        <Alert variant="warning">Sắp hết hạn.</Alert>
      </CardContent>
    </Card>
  );
}
```

## Kiểu props

`DataTableProps`, `BulkActionBarProps`, `DataRegionProps`, `EmptyStateProps`, `ErrorStateProps`, `ForbiddenStateProps`, `HiddenCountNoteProps`, `BadgeProps`, `PluginStateBadgeProps`.
