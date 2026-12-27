# Thao tác hàng loạt, import, export

## Phía UI

Trang khai action và đưa cho `useBulkTable`. Khung lo chọn dòng, "chọn tất cả N kết quả", xác nhận, chia lô 200, kết quả từng dòng.

```tsx
const bulk = useBulkTable<Resource>({
  tableId: 'inventory.resources',          // trùng tableProps.tableId
  actions,                                 // defineBulkAction[]
  loadAll: (max) => collectPages((pageToken) => client.GET('/resources', { query: { page_size: 200, page_token: pageToken, include_total: true } }), max),
  getRowLabel: (r) => r.name,
  onDone: () => void qc.invalidateQueries({ queryKey: ['inventory'] }),
});

return (<>{bulk.element}<ListPage tableProps={{ ...tableProps, enableSelection: true, bulkActions: bulk.bulkActions }} /></>);
```

```ts
export const deleteArchivedResources = defineBulkAction<Resource>({
  id: 'delete-archived',
  tables: ['inventory.resources'],          // chỉ cần khi góp qua slot
  label: 'bulk.delete',                     // khoá i18n của module
  permission: 'resource:archive',
  variant: 'danger',
  appliesTo: (r) => r.status === 'archived',
  confirm: { requireText: 'DELETE' },
  run: ({ api, idempotencyKey, ...ctx }) =>
    createTypedClient<paths>(api).POST('/resources:batchDelete', { body: batchItems(ctx), idempotencyKey }),
});
```

Hai cách đăng ký: truyền trong `actions`, hoặc góp vào slot `list.bulkActions` của `defineModule`. Mẫu: [ResourceList](../../../plugins/inventory/frontend/pages/ResourceList.tsx), [bulk.ts](../../../plugins/inventory/frontend/bulk.ts).

| Trường | Ghi chú |
|---|---|
| `id`, `label`, `permission`, `run` | Bắt buộc khi góp qua slot |
| `mode` | `all_or_nothing` (mặc định) hoặc `per_item` |
| `confirm` | Mặc định hỏi; `{ title, description, danger, requireText }` |
| `supportsFilter` | Cho "chọn tất cả kết quả lọc" |
| `versioned` | Mặc định `true`: `batchItems` gửi `[{ id, version }]` |
| `appliesTo`, `initialParams`, `paramsForm`, `validateParams` | Lọc dòng và ô nhập tham số |

Nguồn kiểu: [bulk](../../../web/packages/webkit-core/src/bulk/bulk.ts).

Nút của người thiếu quyền bị khoá kèm lý do, không bị ẩn.

## Phía server

Route `:batch<Action>` đăng ký bằng `Router.Batch` và [platform/batch](../../../go/platform/batch). Hợp đồng và giới hạn: [bulk actions](../../vi/guides/bulk-actions.md). Server kiểm quyền và version **từng mục**.

## Import và export

```tsx
<ImportWizard kind="inventory.resources" scope={scope} onClose={close} onDone={refresh} />
<ExportDialog open={open} onClose={close} kind="inventory.resources" filter={filter} title={t('resources.exportCsv')} />
```

Từ `@hieunyit/webkit-app`. `kind` phải được backend đăng ký; `ImportWizard` thường đặt trong `Dialog`.

## Kiểm thử

Kiểm: một mục lỗi quyền, một mục sai version, chọn hơn 200 mục. Xem [bulk.test](../../../plugins/inventory/frontend/bulk.test.ts).
