# webkit-core: modules, slots and bulk actions

A module is the unit of frontend declaration: routes, menu, slots, search, translations. A plugin exports one module as the default export of `frontend/index.ts`. A real example: [inventory](../../../../plugins/inventory/frontend/index.ts). How to create a plugin: [the plugin guide](../../guides/plugins.md).

Source: [defineModule.ts](../../../../web/packages/webkit-core/src/modules/defineModule.ts), [types.ts](../../../../web/packages/webkit-core/src/modules/types.ts), [SlotRegistry.tsx](../../../../web/packages/webkit-core/src/slots/SlotRegistry.tsx), [bulk.ts](../../../../web/packages/webkit-core/src/bulk/bulk.ts).

## `defineModule`

```tsx
import { defineModule } from '@hieunyit/webkit-core';

export default defineModule({
  id: 'notes',
  routes: [
    {
      path: '/notes',
      page: async () => ({ default: () => <h1>Notes</h1> }),
      permission: 'note:read',
    },
  ],
  nav: [{ section: 'main', label: 'nav.notes', to: '/notes', permission: 'note:read', order: 30 }],
  i18n: { en: async () => ({ default: { nav: { notes: 'Notes' } } }) },
});
```

| Field | Contents |
|---|---|
| `id` | Matches `^[a-z][a-z0-9_-]{0,62}$`; also the i18n namespace |
| `routes[]` | `path`, `page` (a lazy loader), `title?`, and exactly one of `permission` or `public: true` |
| `nav[]` | `section` (`main`\|`admin`), `label`, `icon?`, `to`, `order?`, and a permission declaration like a route |
| `slots` | Content contributed to slots (below) |
| `contextSwitcher` | A context picker in the top bar; one per app |
| `icons` | Custom menu icons |
| `search.renderResult` | How to render one search result |
| `i18n` | `{vi?, en?}`, each a function that loads JSON |

`defineModule` validates at once and freezes the result. It throws a `ModuleValidationError` when: the `id` is malformed, a route does not start with `/`, a route is under a reserved prefix (`RESERVED_ROUTE_PREFIXES`: `/login`, `/settings`, `/admin`, `/inbox`, `/forgot`, `/reset`, `/invite`, `/reactivate`, `/email`, `/session-expired`), a permission declaration is missing, a slot name is unknown, or a bulk action lacks a unique `id`, `run`, `permission` or `tables`.

Related functions: `validateModules(modules)` (duplicate `id`, duplicate route, route `/`, two context switchers), `assertModulePermissions`, `collectSlots`, `collectBulkActions`, `routeConflictKey`. Types: `WebkitModuleDefinition`, `WebkitModule`, `ModuleRouteDefinition`, `ModuleNavItem`, `ModuleI18nLoaders`, `ModuleSlotsMap`, `PermissionDeclaration`, `LazyComponentLoader`, `BrandConfig`, `SearchResultRenderProps`, `ModuleValidationError`.

`createApp` enables only plugins whose `id` is in `enabled_plugins` of `GET /meta`. A route of a disabled plugin shows a "disabled" page.

## Slots

Public slots (`PUBLIC_SLOTS`, type `PublicSlotName`): `topbar.actions`, `topbar.context`, `home.widgets`, `user.detail.tabs`, `settings.personal.tabs`, `settings.system.sections`. There is also `list.bulkActions` (`BULK_ACTIONS_SLOT`).

Each contribution (`SlotContribution`): `id`, `component` (lazy), `title?`, `order?` (100 by default), `permission?`.

| API | Purpose |
|---|---|
| `SlotProvider` | Takes `modules` |
| `useSlot(name)` | The contributions, already filtered by permission (`RegisteredSlotEntry`) |
| `<Slot name slotProps fallback className onlyId>` | Renders the contributions; each has its own error boundary |
| `useBulkActionSlot(tableId)` | Bulk actions contributed for a table (`RegisteredBulkAction`); **not** filtered by permission |

```tsx
import { Slot } from '@hieunyit/webkit-core';

export function HomeWidgets() {
  return <Slot name="home.widgets" className="grid gap-4" fallback={<p>No widgets yet.</p>} />;
}
```

## Loading plugins and isolating errors

`loadPlugins(loaders)` (type `PluginLoader`) loads the plugin chunks. A broken chunk is logged and skipped, and the app keeps running.

| Component | Purpose |
|---|---|
| `PluginSurface` (`pluginId`, `loader`, `props?`, `fallback?`, `crash?`, `onError?`) | Loads and renders one part of a plugin inside a boundary |
| `PluginErrorBoundary` (`pluginId`, `fallback`, `onRetry`, `onError`) | Catches render errors |
| `PluginCrashNotice` | The default notice when a plugin crashes (`PluginCrashInfo`: `pluginId`, `requestId`, `retry`) |
| `PluginScope` (`pluginId`) | `useAuth().api` becomes `pluginApi`, with its own `QueryClient` |

Types: `PluginErrorBoundaryProps`, `PluginScopeContext`, `PluginScopeValue`, `SlotProps`. `PluginScope` narrows the API to prevent misuse; it is not a security sandbox.

## Bulk actions

Use them when one action applies to many rows. The shell handles the button, the confirmation dialog, batching and per-row results. Connect them to a page with [`useBulkTable`](webkit-app.md).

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

(This example calls a batch endpoint of the core; a plugin calls its own. The `reason` input is declared with `paramsForm`, see [ResourceList.tsx](../../../../plugins/inventory/frontend/pages/ResourceList.tsx).)

`BulkActionDefinition`: `id`, `label`, `icon?`, `permission`, `mode` (`all_or_nothing`\|`per_item`), `confirm` (`true` by default; also for `danger`), `supportsFilter`, `versioned` (`true` by default), `variant`, `appliesTo`, `initialParams`, `paramsForm`, `validateParams`, `run`. A contribution through the slot adds `tables` (`BulkActionContribution`).

- A batch holds at most `BULK_CHUNK_SIZE` (200). "Select all" takes at most `BULK_RESOLVE_MAX` (1000) rows.
- `batchItems(ctx)` returns `{items: [{id, version}]}`. `rowVersion(row)` reads `version` or `etag`. A row without a version gives the error `if_match_required`.
- `runBulk(options)` does not throw: errors are in the result. Cancelling gives `cancelled`.
- A 422 `batch_failed` is mapped back to each `id`; the remaining rows become `skipped` with the code `rolled_back`.

Other functions and types: `collectPages(fetchPage, max?)`, `chunkIds`, `normalizeBulkSuccess`, `normalizeBulkError`, `summarize`, `BulkItemRef`, `BulkMode`, `BulkItemStatus`, `BulkItemResult`, `BulkConfirmOptions`, `BulkRunContext`, `BulkParamsFormProps`, `BulkPage`, `BulkLoadResult`, `BulkProgress`, `BulkRunSummary`, `RunBulkOptions`.

## Tests

[`checkRoutePermissions`](webkit-testkit.md) checks that every route is blocked without its permission. Common mistakes: a route without `permission`, an i18n key in the wrong namespace, a bulk action whose `tables` does not match the table's `tableId`.
