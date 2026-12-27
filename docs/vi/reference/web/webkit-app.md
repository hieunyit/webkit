# webkit-app

Gói dựng ứng dụng hoàn chỉnh: provider, router, shell, trang lỗi, import/export và nối thao tác hàng loạt. Plugin chỉ cần `useUrlState`, `useBulkTable`, `ImportWizard`, `ExportDialog`. Ứng dụng cần `createApp`.

Nguồn: [index.ts](../../../../web/packages/webkit-app/src/index.ts), [createApp.tsx](../../../../web/packages/webkit-app/src/createApp.tsx).

## `createApp(options)`

| Tuỳ chọn (`CreateAppOptions`) | Mặc định | Ý nghĩa |
|---|---|---|
| `modules` | bắt buộc | Module luôn bật |
| `plugins` | `[]` | Plugin; chỉ bật khi `id` có trong `meta.enabled_plugins` (server không trả trường này thì bật hết) |
| `brand` | bắt buộc | `{name, logo?, primaryColor?, primaryForegroundColor?, privacyPolicyUrl?}` |
| `apiBaseUrl` | `/api/v1` | |
| `apiClient` | tạo mới | Thay khi test |
| `defaultLocale` | `vi` | `vi` hoặc `en` |
| `appVersion` | `dev` | Gửi kèm báo lỗi client |
| `history` | lịch sử trình duyệt | Test dùng memory history |
| `initialAuth` | | `{session, user, meta, preferences, permissions, skipInitialFetch}` |

Trả `{App, router, api, i18n, queryClient, mount(target)}`. `mount` nhận selector hoặc phần tử, ném `Mount target "..." not found` khi không thấy. Module sai thì ném ngay ([kiểm tra module](core-modules.md#definemodule)).

```tsx
import { createApp } from '@hieunyit/webkit-app';
import { defineModule, loadPlugins } from '@hieunyit/webkit-core';
import '@hieunyit/webkit-ui/styles.css';

const home = defineModule({
  id: 'notes',
  routes: [{ path: '/notes', page: async () => ({ default: () => <h1>Ghi chú</h1> }), permission: 'note:read' }],
});

export async function start() {
  const plugins = await loadPlugins([]);
  createApp({ modules: [home], plugins, brand: { name: 'Acme', primaryColor: '#2563eb' } }).mount('#root');
}
```

App demo lấy `plugins` từ file sinh bởi `webkit-plugin sync`: [main.tsx](../../../../web/apps/demo/src/main.tsx).

Shell dựng sẵn các route `/`, `/inbox`, `/settings/*`, `/admin/*`; đường dẫn lạ hiện 404. `/reports` chuyển về `/`. React Query: không tự thử lại, không nạp lại khi focus, `staleTime` 5 giây. Lỗi mutation tự hiện toast, trừ khi có `onError` hoặc `meta: { silent: true }`.

## `AppShell` và tìm kiếm

`AppShell` (`modules`, `children`, `overlays?`) vẽ thanh trên, menu và các lớp phủ. Nó cần đủ provider mà `createApp` gắn, nên đa số ứng dụng không dùng trực tiếp. `AppShellOverlays`: `reauthOpen`, `onReauthSubmit`, `onReauthCancel`, `privacyNotice`, `onPrivacyAcknowledge`, `rateLimitSeconds`.

Phím tắt: `Ctrl/Cmd+K` tìm kiếm, `/` ô tìm của trang, `?` danh sách phím tắt.

`GlobalSearchModal` (`open`, `onClose`, `modules`) gọi `GET /search` từ 2 ký tự; module vẽ kết quả bằng `search.renderResult`.

## Trang lỗi

`createApp` dùng sẵn. Tự dùng khi viết route riêng.

| Component | Prop |
|---|---|
| `ForbiddenPage` (403) | `requiredPermission?`, `scope?`, `onGoHome?` |
| `NotFoundPage` (404) | `onGoHome?` |
| `ServerErrorPage` | `requestId?`, `onRetry?`, `onGoHome?`, `plugin?` |
| `OfflinePage` | `onRetry?` |
| `MaintenancePage` | `message?`, `onRetry?` |
| `SessionExpiredPage` | `onSignIn?` |
| `ErrorShell` | `icon`, `iconToneClass`, `title`, `description`, `testId`, `requestId?`, `extra?`, `action?` |

```tsx
import { ForbiddenPage, useOnlineStatus, OfflinePage } from '@hieunyit/webkit-app';

export function Gate({ allowed }: { allowed: boolean }) {
  const online = useOnlineStatus();
  if (!online) return <OfflinePage />;
  return allowed ? <p>OK</p> : <ForbiddenPage requiredPermission="note:read" />;
}
```

## URL state

Bộ lọc, sắp xếp, trang và tab nằm trên URL, nên chia sẻ link và nút back hoạt động.

- `useUrlState(spec)` trả `[state, set]`. `spec` là `{khoá: {default, oneOf?}}`; đặt nó là hằng ngoài component. Giá trị ngoài `oneOf` thành mặc định. `set(patch, {reset?, replace?})` xoá `page_token` trừ khi `patch` có nó.
- `useUrlPagination(pageToken, set, nextPageToken)` trả `{pageToken, hasPrevPage, hasNextPage, onNextPage, onPrevPage}`. Ngăn xếp trang trước nằm trong bộ nhớ: tải lại trang thì "trước" về trang đầu.
- `pagerProps(result)` bỏ `pageToken` để trải vào `DataTable`. `useLocalPagination(token, setToken, next)` cho bảng không dùng URL.
- `pageSizeProps(value, set)` cùng `PAGE_SIZE_FIELD` (mặc định `'50'`, các cỡ ở `PAGE_SIZES`). `PAGE_TOKEN_FIELD` cho khoá `page_token`.
- `useScopeUrlSync()` đồng bộ `scope` với `?scope=`.
- `parseUrlState(spec, raw)`, `sanitizeSearch(raw)`: hàm thuần cho `validateSearch`. Kiểu: `UrlStateField`, `UrlStateSpec`, `UrlState`.

```tsx
import { PAGE_SIZE_FIELD, PAGE_TOKEN_FIELD, pageSizeProps, pagerProps, useUrlPagination, useUrlState } from '@hieunyit/webkit-app';
import { ListPage } from '@hieunyit/webkit-ui';

const SPEC = { q: { default: '' }, page_token: PAGE_TOKEN_FIELD, page_size: PAGE_SIZE_FIELD };

export function Notes({ rows, next }: { rows: { id: string; title: string }[]; next?: string }) {
  const [url, setUrl] = useUrlState(SPEC);
  const paging = useUrlPagination(url.page_token, setUrl, next);
  return (
    <ListPage
      title="Ghi chú"
      searchValue={url.q}
      onSearchChange={(q) => setUrl({ q }, { replace: true })}
      tableProps={{
        tableId: 'notes.list',
        data: rows,
        columns: [{ accessorKey: 'title', header: 'Tiêu đề' }],
        ...pagerProps(paging),
        ...pageSizeProps(url.page_size, setUrl),
      }}
    />
  );
}
```

## Thao tác hàng loạt

`useBulkTable<T>(options)` nối [bulk action](core-modules.md#thao-tác-hàng-loạt) vào `DataTable`. Nó gộp action của trang với action plugin góp qua `list.bulkActions`, khoá nút khi thiếu quyền, hỏi xác nhận, chạy theo lô và cho thử lại dòng lỗi.

`UseBulkTableOptions`: `tableId`, `actions?`, `loadAll?(max)` (bật "chọn tất cả N kết quả"), `reloadRows?`, `scope?`, `getRowLabel?`, `onDone?`. Trả `{bulkActions, element, start(action, rows)}`. Nhớ vẽ `element`. `PendingBulk<T>` mô tả lần chạy đang chờ.

```tsx
import { useBulkTable } from '@hieunyit/webkit-app';
import { batchItems, createTypedClient, defineBulkAction, useAuth, type paths } from '@hieunyit/webkit-core';
import { DataTable } from '@hieunyit/webkit-ui';

type User = { id: string; name: string; version: number };

export function Users({ rows, refetch }: { rows: User[]; refetch: () => void }) {
  const { api } = useAuth();
  const bulk = useBulkTable<User>({
    tableId: 'example.users',
    onDone: refetch,
    actions: [
      defineBulkAction<User>({
        id: 'disable',
        label: 'Khoá',
        permission: 'user:manage',
        run: ({ idempotencyKey, ...ctx }) =>
          createTypedClient<paths>(api).POST('/users:batchDisable', {
            body: { ...batchItems(ctx), reason: 'offboarding' },
            idempotencyKey,
          }),
      }),
    ],
  });
  return (
    <>
      {bulk.element}
      <DataTable<User>
        tableId="example.users"
        data={rows}
        columns={[{ accessorKey: 'name', header: 'Tên' }]}
        enableSelection
        bulkActions={bulk.bulkActions}
      />
    </>
  );
}
```

## Import và export

Server phải đăng ký `kind` tương ứng ([export và import phía Go](../../guides/module-authoring.md)). Import chỉ nhận CSV.

- `ImportWizard`: `kind`, `onClose`, `onDone?(session)`, `params?`, `scope?`, `title?`. Đặt trong `Dialog`.
- `ExportDialog`: `open`, `onClose`, `kind`, `title`, `filter?`. Định dạng `csv` hoặc `json`.

```tsx
import { useState } from 'react';
import { ExportDialog, ImportWizard } from '@hieunyit/webkit-app';
import { Button, Dialog } from '@hieunyit/webkit-ui';

export function Transfer() {
  const [mode, setMode] = useState<'import' | 'export' | null>(null);
  return (
    <>
      <Button onClick={() => setMode('import')}>Nhập CSV</Button>
      <Button onClick={() => setMode('export')}>Xuất</Button>
      <Dialog open={mode === 'import'} onClose={() => setMode(null)} title="Nhập CSV">
        <ImportWizard kind="inventory.resources" onClose={() => setMode(null)} />
      </Dialog>
      <ExportDialog open={mode === 'export'} onClose={() => setMode(null)} kind="inventory.resources" title="Xuất" />
    </>
  );
}
```

Muốn tự làm giao diện ([api.ts](../../../../web/packages/webkit-app/src/dataio/api.ts)):

| Hàm | Việc |
|---|---|
| `fetchTemplateFields(api, kind)` | Cột của file mẫu |
| `uploadImport(api, {csv, filename, kind, mode, scope?, params?})` | `mode` `create_only`\|`upsert` |
| `waitImport`, `waitImportCommit` | Chờ trạng thái ổn định (`PollOptions`: `signal?`, `delaysMs?`, `onUpdate?`) |
| `commitImport(api, id, skipErrors)`, `listImportRows(api, id, status?, pageSize = 20)` | |
| `createExport(api, {kind, format, filter?})`, `waitExport`, `downloadExport(api, job)` | |
| `downloadListCsv(api, path, query, filename)` | CSV của một danh sách. Quá 5000 dòng ném `CsvTooLargeError`; phản hồi không phải CSV ném `CsvUnsupportedError` |
| `saveBlob(blob, filename)` | Tải xuống |
| `parseCsv`, `serializeCsv`, `autoMap(sourceHeaders, targetFields)`, `remapCsv(rows, mapping, fields)`, `readText(blob)` | Xử lý CSV; `autoMap` cho `-1` với cột không khớp |

Kiểu: `ImportStatus`, `ExportStatus`, `PollOptions`, `ImportWizardProps`, `ExportDialogProps`.

## Báo lỗi client

`reportUncaught(api, err, {appVersion, pathname?})` gửi lỗi về `POST /client-errors` (bỏ trùng trong 5 giây, cắt bớt nội dung). `installGlobalErrorReporting(api, appVersion, getPathname?)` gắn bộ bắt lỗi toàn cục và trả hàm gỡ. `createApp` đã gắn sẵn.

## Test

Dùng [webkit-testkit](webkit-testkit.md). Đừng gọi `createApp` thật trong test component nhỏ.
