# Trang danh sách

Dùng `ListPage<T>` khi người dùng cần xem, tìm, lọc và thao tác trên nhiều bản ghi. Một bản ghi thì dùng [trang chi tiết](detail-page.md). Vài con số thì dùng [widget](widgets.md). Không tự dựng bảng bằng `<table>` cho dữ liệu có phân trang: bạn sẽ mất phân trang keyset, chọn nhiều dòng, trạng thái lỗi/rỗng/403 và bố cục mobile.

Mã tham chiếu: [ResourceList](../../../plugins/inventory/frontend/pages/ResourceList.tsx). Generator `new <id> --crud` cũng sinh sẵn `pages/ListPage.tsx` cùng dạng này.

## Ai giữ cái gì

- **Trang** giữ dữ liệu: `useQuery`, state bộ lọc, state dialog.
- **`ListPage`** chỉ vẽ: tiêu đề, ô tìm, bộ lọc, nút và bảng. Nó không tự gọi API.
- **URL** giữ bộ lọc, thứ tự và `page_token`, để tải lại hoặc gửi link vẫn đúng trang.

## Ví dụ tối thiểu

Phải gồm đủ bốn phần: URL state, query key, phân trang, quyền.

```tsx
import { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { createTypedClient, useAuth } from '@hieunyit/webkit-core';
import { useUrlPagination, useUrlState } from '@hieunyit/webkit-app';
import { ListPage } from '@hieunyit/webkit-ui';
import type { components, paths } from '../api/schema';

type Item = components['schemas']['TicketsItem'];

const URL_SPEC = {
  q: { default: '' },
  order: { default: 'name' },
  page_token: { default: '' },
} as const;

export default function TicketList() {
  const { t } = useTranslation('tickets');
  const { api } = useAuth();
  const client = useMemo(() => createTypedClient<paths>(api), [api]);
  const [url, setUrl] = useUrlState(URL_SPEC);

  const query = useQuery({
    queryKey: ['tickets', 'list', url.q, url.order, url.page_token],
    queryFn: () =>
      client.GET('/tickets', {
        query: { q: url.q || undefined, order_by: url.order, page_token: url.page_token || undefined },
      }),
  });
  const paging = useUrlPagination(url.page_token, setUrl as never, query.data?.next_page_token);

  const columns = useMemo(() => [{ id: 'name', accessorKey: 'name', header: t('fields.name') }], [t]);

  return (
    <ListPage<Item>
      title={t('title')}
      searchValue={url.q}
      onSearchChange={(q) => setUrl({ q }, { replace: true })}
      onClearAllFilters={() => setUrl({ q: '', page_token: '' })}
      tableProps={{
        tableId: 'tickets.tickets',
        data: query.data?.items ?? [],
        columns,
        isLoading: query.isLoading,
        error: query.error,
        onRetry: () => void query.refetch(),
        onClearFilters: () => setUrl({ q: '', page_token: '' }),
        orderBy: url.order,
        onOrderByChange: (order) => setUrl({ order }),
        ...paging,
      }}
    />
  );
}
```

`client` và kiểu `Item` lấy từ `frontend/api/schema.d.ts`, sinh từ OpenAPI của plugin. Xem [dữ liệu và cache](data-fetching.md).

## Props

`ListPage<T>` ([PageTemplates](../../../web/packages/webkit-ui/src/templates/PageTemplates.tsx)):

| Prop | Ý nghĩa |
|---|---|
| `title`, `description`, `headingLevel` | Tiêu đề trang (`headingLevel` 1 hoặc 2) |
| `primaryAction`, `secondaryActions` | Nút chính và nút phụ |
| `searchValue`, `onSearchChange`, `searchPlaceholder`, `searchDebounceMs` | Ô tìm. `searchDebounceMs` mặc định 0: tự debounce nếu gọi server theo từng phím |
| `filters` | `{ key, label, value, options, onChange, valueLabel? }[]`; `options` là `{ value, label, group? }[]` |
| `onClearAllFilters`, `filterChips`, `filterControls` | Xoá lọc, chip và điều khiển lọc tự viết |
| `clientSide` | Lọc/sắp xếp trong trình duyệt. Chỉ dùng khi đã tải **toàn bộ** dữ liệu |
| `savedFilters`, `onApplySavedFilter`, `onSaveFilter` | Bộ lọc đã lưu |
| `hiddenCount` | Số bản ghi bị ẩn do scope (server trả khi có `include_hidden_count`) |
| `tableProps` | [`DataTableProps<T>`](../../../web/packages/webkit-ui/src/components/DataTable.tsx) |

`tableProps` hay dùng:

| Prop | Ý nghĩa |
|---|---|
| `tableId` | Định danh ổn định `<plugin>.<bảng>`. Lưu bố cục cột; action hàng loạt khớp theo nó |
| `data`, `columns` | Cột theo TanStack `ColumnDef`. `id` phải ổn định |
| `isLoading`, `error`, `onRetry` | Trạng thái tải và lỗi |
| `onCreate`, `createLabel`, `onClearFilters`, `emptyTitle`, `emptyDescription` | Trạng thái rỗng |
| `onRowClick`, `getRowLabel` | Bấm dòng; tên dòng cho trình đọc màn hình |
| `orderBy`, `onOrderByChange` | Sắp xếp phía server (`order_by`, `-name` là giảm dần) |
| `hasPrevPage`, `hasNextPage`, `onPrevPage`, `onNextPage`, `pageSize`, `onPageSizeChange` | Phân trang (`pageSize` mặc định 50) |
| `totalSize` | Tổng số, chỉ có khi gọi `include_total` |
| `enableSelection`, `bulkActions`, `selectionResetKey` | [Thao tác hàng loạt](bulk-actions.md) |
| `onExportCsv`, `onInlineEdit` | Xuất file, sửa tại ô |

Cột nhận `meta: { hideOnMobile, nowrap, defaultHidden, editable }`. Chỉ ẩn trên mobile cột mà trang chi tiết có.

Nút trong ô phải gọi `e.stopPropagation()` nếu dòng cũng có `onRowClick`.

## Loading, rỗng, lỗi, 403

Truyền `isLoading` và `error` là đủ; bảng tự chọn:

| Tình huống | Bảng hiện |
|---|---|
| `error` là 403 `permission_denied` | "Không đủ quyền" kèm `required_permission` |
| Đang tải | Khung tải |
| Lỗi khác | Thông báo dịch theo `code`, `request_id`, nút thử lại |
| Rỗng khi đang lọc | Trạng thái "không khớp", nút xoá lọc |
| Rỗng thật | `emptyTitle`, nút `onCreate` |

Không tự bắt lỗi của query rồi trả `data: []`: người dùng sẽ tưởng không có dữ liệu.

Cả trang đã có guard theo `permission` của route ([routing](routing.md)). 403 trong bảng chỉ xảy ra khi quyền đổi giữa chừng hoặc endpoint đòi quyền khác route.

## Quyền trên nút

Khoá nút và nói lý do, thay vì ẩn:

```tsx
const canWrite = usePermission('tickets:write').allowed;
<Button disabledReason={canWrite ? undefined : t('requiresWrite')} onClick={openCreate}>{t('create')}</Button>
```

Chi tiết ở [quyền UI](permissions.md). Server vẫn kiểm lại mọi request.

## Phân trang

Server dùng keyset: chỉ có `page_token` và `next_page_token`, không có số trang. `useUrlPagination` nhớ các token đã đi qua trong bộ nhớ; sau khi tải lại, "trang trước" về trang đầu. `set()` của `useUrlState` tự xoá `page_token` khi bạn đổi khoá khác, nên đổi lọc luôn về trang đầu. Cho người dùng chọn cỡ trang bằng `PAGE_SIZE_FIELD` và `pageSizeProps` của `@hieunyit/webkit-app` ([urlState](../../../web/packages/webkit-app/src/lib/urlState.ts)).

## Kiểm thử

```tsx
import { renderModule } from '@hieunyit/webkit-testkit';
import tickets from '../index';

it('shows rows from the API', async () => {
  const r = renderModule(tickets, {
    path: '/tickets',
    permissions: ['tickets:read'],
    api: { '/tickets': { items: [{ id: 't1', name: 'Printer', status: 'active', attributes: {}, version: 1 }] } },
  });
  expect(await r.findByText('Printer')).toBeTruthy();
});
```

Xem [kiểm thử frontend](testing.md). Kiểm thêm: URL có giá trị lạ (`oneOf` đưa về mặc định), rỗng, lỗi, thiếu quyền ghi.

## Lỗi hay gặp

- Query key thiếu một bộ lọc, scope hoặc `page_token`: hiện dữ liệu cũ.
- Query key không bắt đầu bằng id plugin: dễ invalidate sai. Luôn `['tickets', ...]`.
- Sửa `items` rồi lọc trong trình duyệt khi server phân trang: mất kết quả ở trang khác.
- Tạo `columns` không `useMemo`: bảng dựng lại mỗi lần render.
- Gọi `fetch` trực tiếp: ESLint của plugin từ chối.
