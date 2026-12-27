# webkit-core: module, slot và thao tác hàng loạt

Module là đơn vị khai báo frontend: route, menu, slot, tìm kiếm, bản dịch. Plugin export một module mặc định từ `frontend/index.ts`. Ví dụ thật: [inventory](../../../../plugins/inventory/frontend/index.ts). Cách tạo plugin: [hướng dẫn plugin](../../../en/guides/plugins.md).

Nguồn: [defineModule.ts](../../../../web/packages/webkit-core/src/modules/defineModule.ts), [types.ts](../../../../web/packages/webkit-core/src/modules/types.ts), [SlotRegistry.tsx](../../../../web/packages/webkit-core/src/slots/SlotRegistry.tsx), [bulk.ts](../../../../web/packages/webkit-core/src/bulk/bulk.ts).

## `defineModule`

```tsx
import { defineModule } from '@hieunyit/webkit-core';

export default defineModule({
  id: 'notes',
  routes: [
    {
      path: '/notes',
      page: async () => ({ default: () => <h1>Ghi chú</h1> }),
      permission: 'note:read',
    },
  ],
  nav: [{ section: 'main', label: 'nav.notes', to: '/notes', permission: 'note:read', order: 30 }],
  i18n: { vi: async () => ({ default: { nav: { notes: 'Ghi chú' } } }) },
});
```

| Trường | Nội dung |
|---|---|
| `id` | Khớp `^[a-z][a-z0-9_-]{0,62}$`; cũng là namespace i18n |
| `routes[]` | `path`, `page` (hàm nạp lười), `title?`, và đúng một trong `permission` hoặc `public: true` |
| `nav[]` | `section` (`main`\|`admin`), `label`, `icon?`, `to`, `order?`, và khai quyền như route |
| `slots` | Nội dung góp vào slot (dưới) |
| `contextSwitcher` | Thành phần chọn ngữ cảnh trên thanh trên; cả app chỉ một |
| `icons` | Icon riêng cho menu |
| `search.renderResult` | Cách vẽ một kết quả tìm kiếm |
| `i18n` | `{vi?, en?}`, mỗi cái là hàm nạp JSON |

`defineModule` kiểm ngay và đóng băng kết quả. Nó ném `ModuleValidationError` khi: `id` sai dạng, route không bắt đầu bằng `/`, route nằm dưới tiền tố dành riêng (`RESERVED_ROUTE_PREFIXES`: `/login`, `/settings`, `/admin`, `/inbox`, `/forgot`, `/reset`, `/invite`, `/reactivate`, `/email`, `/session-expired`), thiếu khai quyền, tên slot lạ, hoặc bulk action thiếu `id` duy nhất, `run`, `permission`, `tables`.

Hàm liên quan: `validateModules(modules)` (trùng `id`, trùng route, route `/`, hai context switcher), `assertModulePermissions`, `collectSlots`, `collectBulkActions`, `routeConflictKey`. Kiểu: `WebkitModuleDefinition`, `WebkitModule`, `ModuleRouteDefinition`, `ModuleNavItem`, `ModuleI18nLoaders`, `ModuleSlotsMap`, `PermissionDeclaration`, `LazyComponentLoader`, `BrandConfig`, `SearchResultRenderProps`, `ModuleValidationError`.

`createApp` chỉ bật plugin có `id` trong `GET /meta` `enabled_plugins`. Route của plugin bị tắt hiện trang báo tắt.

## Slot

Slot công khai (`PUBLIC_SLOTS`, kiểu `PublicSlotName`): `topbar.actions`, `topbar.context`, `home.widgets`, `user.detail.tabs`, `settings.personal.tabs`, `settings.system.sections`. Ngoài ra có `list.bulkActions` (`BULK_ACTIONS_SLOT`).

Mỗi phần góp (`SlotContribution`): `id`, `component` (nạp lười), `title?`, `order?` (mặc định 100), `permission?`.

| API | Công dụng |
|---|---|
| `SlotProvider` | Nhận `modules` |
| `useSlot(name)` | Danh sách phần góp, đã lọc theo quyền (`RegisteredSlotEntry`) |
| `<Slot name slotProps fallback className onlyId>` | Vẽ các phần góp; mỗi phần có error boundary riêng |
| `useBulkActionSlot(tableId)` | Bulk action góp cho bảng (`RegisteredBulkAction`); **không** lọc quyền |

```tsx
import { Slot } from '@hieunyit/webkit-core';

export function HomeWidgets() {
  return <Slot name="home.widgets" className="grid gap-4" fallback={<p>Chưa có widget.</p>} />;
}
```

## Nạp plugin và cô lập lỗi

`loadPlugins(loaders)` (kiểu `PluginLoader`) nạp các chunk plugin. Chunk hỏng được ghi log rồi bỏ qua, app vẫn chạy.

| Component | Công dụng |
|---|---|
| `PluginSurface` (`pluginId`, `loader`, `props?`, `fallback?`, `crash?`, `onError?`) | Nạp và vẽ một phần của plugin trong boundary |
| `PluginErrorBoundary` (`pluginId`, `fallback`, `onRetry`, `onError`) | Chặn lỗi render |
| `PluginCrashNotice` | Thông báo mặc định khi plugin lỗi (`PluginCrashInfo`: `pluginId`, `requestId`, `retry`) |
| `PluginScope` (`pluginId`) | `useAuth().api` thành `pluginApi`, `QueryClient` riêng |

Kiểu: `PluginErrorBoundaryProps`, `PluginScopeContext`, `PluginScopeValue`, `SlotProps`. `PluginScope` thu hẹp API để tránh dùng nhầm; nó không phải sandbox bảo mật.

## Thao tác hàng loạt

Dùng khi một thao tác áp lên nhiều dòng. Shell lo nút, hộp xác nhận, chia lô và kết quả từng dòng. Gắn vào trang bằng [`useBulkTable`](webkit-app.md).

```tsx
import { batchItems, createTypedClient, defineBulkAction, type paths } from '@hieunyit/webkit-core';

type Row = { id: string; version: number; status: string };

export const disableUsers = defineBulkAction<Row, { reason: string }>({
  id: 'disable',
  tables: ['example.users'],
  label: 'bulk.disable',
  permission: 'user:manage',
  variant: 'danger',
  appliesTo: (r) => r.status === 'active',
  initialParams: { reason: '' },
  validateParams: (p) => (p.reason.trim() ? undefined : 'bulk.reasonRequired'),
  run: ({ api, params, idempotencyKey, ...ctx }) =>
    createTypedClient<paths>(api).POST('/users:batchDisable', {
      body: { ...batchItems(ctx), reason: params.reason.trim() },
      idempotencyKey,
    }),
});
```

(Ví dụ gọi endpoint batch của lõi; plugin gọi endpoint batch của chính nó. Ô nhập `reason` khai bằng `paramsForm`, xem [ResourceList.tsx](../../../../plugins/inventory/frontend/pages/ResourceList.tsx).)

`BulkActionDefinition`: `id`, `label`, `icon?`, `permission`, `mode` (`all_or_nothing`\|`per_item`), `confirm` (mặc định `true`; `danger` mặc định `true`), `supportsFilter`, `versioned` (mặc định `true`), `variant`, `appliesTo`, `initialParams`, `paramsForm`, `validateParams`, `run`. Góp qua slot thì thêm `tables` (`BulkActionContribution`).

- Lô tối đa `BULK_CHUNK_SIZE` (200). "Chọn tất cả" lấy tối đa `BULK_RESOLVE_MAX` (1000) dòng.
- `batchItems(ctx)` trả `{items: [{id, version}]}`. `rowVersion(row)` đọc `version` hoặc `etag`. Dòng thiếu phiên bản cho lỗi `if_match_required`.
- `runBulk(options)` không ném lỗi: lỗi nằm trong kết quả. Huỷ cho `cancelled`.
- Lỗi 422 `batch_failed` được gán về từng `id`; dòng còn lại thành `skipped` với mã `rolled_back`.

Hàm và kiểu khác: `collectPages(fetchPage, max?)`, `chunkIds`, `normalizeBulkSuccess`, `normalizeBulkError`, `summarize`, `BulkItemRef`, `BulkMode`, `BulkItemStatus`, `BulkItemResult`, `BulkConfirmOptions`, `BulkRunContext`, `BulkParamsFormProps`, `BulkPage`, `BulkLoadResult`, `BulkProgress`, `BulkRunSummary`, `RunBulkOptions`.

## Test

[`checkRoutePermissions`](webkit-testkit.md) kiểm mọi route bị chặn khi thiếu quyền. Lỗi hay gặp: route thiếu `permission`, khoá i18n đặt sai namespace, bulk action khai `tables` không khớp `tableId` của bảng.
