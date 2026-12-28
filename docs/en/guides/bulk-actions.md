# Bulk actions

Select several rows in a table and do one thing to all of them: disable users, remove members, delete role bindings,
cancel/retry jobs, label or archive resources. Backend: `go/platform/batch` + `module.Router.Batch`.
Frontend: `BulkActionBar`, `defineBulkAction`, the slot `list.bulkActions` (last part).

## HTTP contract

`POST /<collection>:batch<Action>`, JSON body:

| Field | Meaning |
|---|---|
| `items` | For an action that **changes existing objects** (the default): an array of `{id, version}`, 1-200, unique ids (schema `BatchItems`). `version` is the object's version field in the list/GET, from the same source as the ETag `"v<version>"`. |
| `ids` | Only for an action that **does not change existing objects** (it creates, e.g. `:batchAdd` of members) or takes If-Match from the parent object (`:batchRemove` of members): an array of UUIDs, 1-200, unique. |
| `filter` | The `batch` package still supports it (`Spec.Filter` + `Spec.FilterKeys`) for actions that need no version, but **no action uses it**: a filter carries no version (see below). |
| other parameters | Specific to each action (`reason`, `labels`, `expires_at`...), shared by every id. An unknown field is 422. |

Sending two of `items`/`ids`/`filter`, or none of them, is 422 `validation_failed`.

**If-Match per object (spec 5.1).** A batch that changes existing objects must carry the version of each object:

- Sending `ids` or `filter`, or an item without `version`, is **428 `if_match_required`** for the whole request (in both modes).
- The version is compared on the locked row (`Spec.Lock`), after the object's permission check and before `Apply`. A version that is no longer
  current is an error of that item with the code **`etag_mismatch`** ("The data has changed, reload it"):
  `all_or_nothing` rolls the whole batch back (422 `batch_failed`), in `per_item` only that item fails.
- The client reads the row again (new version) and sends again; `useBulkTable` does this when you press "Retry".
- There is no filter mode: "select all N results" loads the matching rows (with versions) through the list endpoint and then sends
  `items` in batches of 200 (a two-step flow, DECISIONS 2026-12-15).

**Limit of 200.** More than 200 items returns 422 `batch_too_large` with `count` (items sent) and `max` (200). The client splits
and sends batches of ≤ 200.

**Modes** (fixed per action, recorded in the operation's `x-batch-mode`; the client does not send it):

- `all_or_nothing` (default): one transaction. Each id runs in a savepoint, so the errors of every id are collected. If any id
  fails, everything is rolled back and the response is 422 `batch_failed`:
  `{"code": "batch_failed", "errors": [{"id", "code", "message"}], ...}` (schema `BatchFailedProblem`). `code` is the same
  stable error code as the single-object endpoint (`permission_denied`, `not_found`, `self_action_forbidden`,
  `invalid_state_transition`, `idp_managed`, `last_super_admin`...), or `etag_mismatch` for an old version.
- `per_item`: a failed id is rolled back to its savepoint, the other ids commit. Always 200.

**Large batches**: by default each id runs in its own savepoint. PostgreSQL caches only 64 subtransactions per
backend; a savepoint that wrote and was released keeps its id until the commit, so a batch with more than 64 successful ids overflows the cache (every
snapshot in the cluster has to read `pg_subtrans` while the transaction runs). With `Reapplicable: true` in the Spec, the first 48 ids
still get a savepoint each, and the rest share at most 12 group savepoints. When an id in a group fails, the whole group
rolls back and the ids that had succeeded run `Apply` again, so one id can run `Apply` several times (once more
for each failed id after it in the group; an `all_or_nothing` batch that already has an error does not run them again, because it will roll back). Set it only when
`Apply`:

- changes state only through `tx`, puts every other effect (mail, outbound calls) in `batch.AfterCommit`, and does not write its own
  denial audit for an id that later succeeds;
- gives the same result when it runs again on the same transaction state with the rows held by `Spec.Lock`.

Savepoints that `Apply` opens itself also count towards the limit of 64: if `Apply` opens and releases savepoints, do not set it.

An example in the core: `:batchAdd` of group members locks the group (`FOR KEY SHARE`), the users (`FOR SHARE`) and the existing
memberships (`FOR UPDATE`) in id order, then checks through the batch's transaction that the users are still active and that no privilege is escalated.

**200** (`BatchResult`): `{batch_id, mode, total, succeeded, failed, results: [{id, status: ok|error, code?, message?}]}`.

**Idempotency-Key**: the shared middleware stores and replays the response (same `batch_id`, header `Idempotent-Replayed: true`).
Sending the same key with another body is 422 `idempotency_key_reused`.

**Audit**: one event per object (the same action as the single-object endpoint); all events of the batch share a `batch_id`.
Look them up with `GET /audit-events?batch_id=<batch_id>`. A batch that was rolled back leaves no event.

**Locks and audit (deadlock avoidance)**: ids are sorted. `Spec.Lock` (usually `batch.LockRows("<table>")`) locks every
target row in id order before the first id runs. The audit of the whole batch is held back and written once right before
the commit, so the audit chain head is held only during that last write, as in the single-object endpoint. An item that was rolled back
leaves no audit. A deadlock or serialization failure (40P01, 40001) returns 503 `unavailable` with `Retry-After`;
the client sends again with the same Idempotency-Key.

**If-Match**: per object, through `items[].version` (see above). Every other check (state, permission, blocking
actions on yourself, super admin) stays the same.

## Permissions: exactly like the single-object endpoint

- The route has the same options as the single-object endpoint: `Require(perm)` globally, or `Require(perm)` +
  `AnyScope(kind)` when the object has a scope. `Router.Batch` never widens permissions by itself.
- An id that does not exist is checked globally first, like `Scoped`. Someone with permission in only some scopes gets
  `permission_denied` and not `not_found`, so nobody can probe which ids exist.
- For each id, the package checks `Spec.Permission` (and `Spec.MorePermissions` depending on the parameters) on that object's scope
  (`Spec.Scope`). One decision per (permission, scope) pair.
- `Spec.Apply` calls the same service function as the single-object endpoint, so its own guards (disabling yourself, super admin,
  anonymized accounts, IdP-managed members, privilege escalation when adding to a group, the last super admin)
  stay in place and are not rewritten.
- When the permission check of the single-object endpoint is more complex than one permission on one scope (role bindings, jobs), leave
  `Permission` empty and call that same check in `Apply` (`prepareDeleteBinding`, `cancelJobIn`).
- The version is compared after the permission check: someone who may not act on an object gets `permission_denied`/`not_found`,
  never `etag_mismatch`, so an old version does not reveal an object. An action that checks permissions in `Apply`
  (`Permission ""`) calls `batch.CheckVersion` exactly where the single-object endpoint compares If-Match.
- Denial audit: every object refused with `permission_denied` or `self_action_forbidden` (by the package's
  check, or returned by `Apply`) gets one `authz.permission_denied` entry with the result `denied`. The entry has the `batch_id`,
  the object as target, its scope, and `{permission, route, code}`. It is written in a separate tx after the batch tx
  ends, so it survives the rollback of an all_or_nothing batch. `Spec.TargetType` names the object type; if empty, the name is derived
  from the route (`/role-bindings:batchDelete` → `role_binding`). The module does not write this itself.

## Built-in endpoints

| Endpoint | Permission (route / per item) | Mode | Target / version |
|---|---|---|---|
| `POST /users:batchDisable` `{reason}` | user:manage | all_or_nothing | `items` (the user's version) |
| `POST /users:batchEnable` | user:manage | all_or_nothing | `items` |
| `POST /users:batchResendInvitation` | user:manage | per_item | `items` |
| `POST /groups/{group_id}/members:batchAdd` `{expires_at?}` (ids are user_ids) | group:manage | all_or_nothing | `ids` (creates, `x-batch-creates`) |
| `POST /groups/{group_id}/members:batchRemove` | group:manage | all_or_nothing | `ids` + the group's If-Match header (like DELETE of a member) |
| `POST /role-bindings:batchDelete` | member:manage on the scope of each binding; removing a super admin needs super admin + step-up | all_or_nothing | `items` |
| `POST /jobs:batchCancel` | the job's creator or system:manage (a job you cannot see is not_found) | all_or_nothing | `items` (the job's version) |
| `POST /jobs:batchRetry` | system:manage | per_item | `items` |
| `POST /resources:batchUpdate` `{labels?, status?: archived, reason?}` | resource:write (+ resource:archive when archiving) on the scope of each resource | all_or_nothing | `items` |
| `POST /resources:batchDelete` (archived resources only) | resource:archive on the scope of each resource | all_or_nothing | `items` |

`labels` of `:batchUpdate` is a merge patch (null deletes a label). Bulk archiving uses the same edit as `:archive`.

## Writing a bulk action for a module

1. Move the "work on one object inside a tx" part of the single-object handler into a function. For example `deleteIn(ctx, tx, id)`,
   which returns a `*module.Change`, or `disableUserIn(ctx, tx, id, ...)`, which audits by itself. The single-object handler calls this function too.
2. Declare the route:

```go
r.Batch("/resources:batchUpdate", m.handleBatchUpdate, module.Require("resource:write"), module.AnyScope(scopeKind))

func (m *InventoryModule) handleBatchUpdate(w http.ResponseWriter, r *http.Request) {
	batch.Handler(batch.Spec[batchUpdateParams]{
		Deps:            func() module.Deps { return m.deps },
		Permission:      "resource:write",
		MorePermissions: func(p *batchUpdateParams) []string { /* resource:archive when archiving */ },
		Scope:           m.batchScopes,                              // func(ctx, tx, ids) (map[id]*ScopeRef, error)
		Lock:            batch.LockRows("inventory.resources"),      // lock rows in id order
		Versions:        batch.RowVersions("inventory.resources"),   // => body items [{id, version}], compared like If-Match
		Validate:        func(p *batchUpdateParams) []apierr.FieldError { ... }, // once, before any id
		Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, p *batchUpdateParams) (*module.Change, error) {
			// the same edit as PATCH / :archive, on the row locked in tx; return a Change for audit (batch_id is added for you)
		},
	})(w, r)
}
```

3. When `Apply` returns an `*apierr.Error` (4xx), it is that id's error. Any other error (DB, a bug) aborts the whole request with a 500.
4. Declare `Lock` (locks the target rows in id order). An action that changes existing objects declares `Versions` (usually
   `batch.RowVersions("<table>")`, which reads the `version` column of the locked row); if `Apply` checks permissions itself (`Permission ""`),
   declare `Versioned: true` and call `batch.CheckVersion(ctx, current)` after that check. An action that only creates leaves
   both empty (it takes `ids`). Declare `Finish` when the whole batch needs one shared step, for example one summary
   notification instead of one per item (`:batchAdd` of group members). Work outside the DB (sending mail) must go through `batch.AfterCommit(ctx, fn)`. That function runs only after the batch has committed, and
   does not run for ids that were rolled back.
5. The list must return the `version` of each row (the client needs it to build `items`).
6. OpenAPI: declare the operation with `x-batch-mode`, `Idempotency-Key`, a body `required: [items]` with
   `items: BatchItems` (core), 200 `BatchOk`, 428 `PreconditionRequired`. For a module, write the 422 error as
   `oneOf [Problem, BatchFailedProblem]` (the core uses `responses/BatchFailed`). The Spectral rule `wk-if-match` catches a batch on
   versioned objects that takes `ids`/`filter` or lacks a 428; an action that only creates declares `x-batch-creates: true`. See
   `plugins/inventory/api/inventory.openapi.yaml`.
7. Tests: a batch that mixes allowed and forbidden ids, checking 422 `batch_failed` and that nothing changed. Also the 201-item cap,
   `ids` → 428, an old version → `etag_mismatch` and rollback, an `Idempotency-Key` replay, and the `batch_id` in audit.
   See `plugins/inventory/backend/batch_test.go`, `plugins/inventory/backend/batch_versions_test.go`.

## Table layouts stored on the server

There is no separate endpoint. Layouts are saved in `PATCH /me/preferences {"table_layouts": {"<table key>": TableLayoutConfig | null}}`
(a merge patch: only the keys sent are touched, null deletes). The server checks:

- at most 50 tables; table key `^[A-Za-z0-9][A-Za-z0-9_.:-]{0,99}$`;
- each table has only `columns` (required: the order of EVERY column known when saving), `hidden` (hidden columns), `widths`, `pinned`; `hidden` and `pinned` must be in `columns`. A column that is in the code but not in `columns` (added later) is shown by default; without `hidden`, every column in `columns` is shown;
- at most 100 columns, column id `^[A-Za-z0-9_.:-]{1,64}$`, unique;
- widths are integers 40-2000;
- `table_layouts` as a whole is at most 32 KB, more is 413.

A violation is 422 `validation_failed` with the pointer `/table_layouts/<key>/...`.

## Frontend

Three layers, all opt-in; an existing table does not change unless `enableSelection` is set:

| Layer | Package | Job |
|---|---|---|
| `DataTable` + `BulkActionBar` | `@hieunyit/webkit-ui` | Checkboxes, whole-page selection, Shift+click, Esc, the "select all N" banner, the bar that sticks to the bottom |
| `defineBulkAction`, `runBulk`, `batchItems`, `collectPages`, slot `list.bulkActions` | `@hieunyit/webkit-core` | Declaring an action, splitting into batches of ≤200, sending `items` with versions, normalizing the results of both modes |
| `useBulkTable` | `@hieunyit/webkit-app` | Connecting an action to a table: permission check, confirmation dialog, progress, per-row results, retry |

### Selecting rows (DataTable)

- `enableSelection` adds a checkbox column. The header checkbox selects or clears the page, and is `indeterminate` when only part of the page is selected.
- Shift+click (or Shift+Space) selects or clears the whole range from the row clicked before.
- Esc clears the selection when the focus is in the table or on the bar. Esc in an input (inline edit, search) is not captured.
- The selection survives paging, because it is a list of loaded rows. Changing `selectionResetKey` clears it; pass the current filter string there.
- The banner "Select all N results that match the filter" appears only when three conditions hold: the whole page is selected, `totalSize` is larger than the number selected, and at least one action has `supportsFilter` (this needs `useBulkTable({ loadAll })`). The selection is then `{kind: 'filter', count}`; at run time the matching rows are loaded through `loadAll` (with versions, at most `BULK_RESOLVE_MAX = 1000`) and sent as `items` in batches. An action without filter support is disabled with the reason "Only applies to loaded rows". If no action supports filters, the selection is limited to loaded ids.
- `BulkActionBar` has `role="toolbar"` and announces the count through `aria-live`. A button without permission stays visible but disabled, with the reason printed next to it so that keyboard and screen reader users get it too. It can be used on its own: `<BulkActionBar count actions onClear />`.
- `getRowLabel(row)` labels the checkbox (`Select row <label>`) and the result table.

### Declaring an action

```ts
import { batchItems, defineBulkAction } from '@hieunyit/webkit-core';

const archive = defineBulkAction<Resource, { reason: string }>({
  id: 'archive',
  label: t('bulk.archive'),          // a translated string (in a page) or an i18n key of the module (through the slot)
  icon: Archive,
  permission: 'resource:archive',    // no permission → disabled button + reason
  mode: 'all_or_nothing',            // descriptive only; the client handles both modes
  variant: 'danger',
  supportsFilter: true,              // accepts "all N results": loads rows through loadAll, then sends items
  // versioned: false                // only for an action that creates: sends ids, no version needed
  appliesTo: (r) => r.status === 'active', // rows that do not fit are dropped before sending (the dialog shows the number)
  confirm: { requireText: 'ARCHIVE' }, // false = run at once; default true
  initialParams: { reason: '' },
  paramsForm: ({ value, onChange }) => <Input value={value.reason} onChange={(e) => onChange({ reason: e.target.value })} />,
  validateParams: (p) => (p.reason.trim() ? undefined : t('bulk.reasonRequired')),
  run: ({ params, idempotencyKey, ...ctx }) =>
    inventoryApi.POST('/resources:batchUpdate', {
      body: { ...batchItems(ctx), status: 'archived', reason: params.reason }, // items: [{id, version}]
      idempotencyKey,
    }),
});
```

`run` sends one batch (at most 200 items) through the typed client. It only has to return the body (or let the client throw `ApiError`); `runBulk` does the rest:

- A `versioned` action (the default) gets `ctx.items = [{id, version}]`, with the version taken from the row (`rowVersion`: the field `version`, or an `etag` like `"v12"`). A row without a version reports `if_match_required` and is not sent.
- Splits by `BULK_CHUNK_SIZE = 200` and sends the batches one after another. Each batch has its own `Idempotency-Key`; a retry uses a new key.
- 2xx with `results[]` (per_item mode): each id is `ok` or `error`. Without `results` (204): every id counts as ok.
- 422 with `errors[]` (`batch_failed`): each id gets its error by `id`, by a `pointer` such as `/ids/N` or `/items/N`, or by `failed_ids`. The other ids of the batch are `skipped` (`rolled_back`), because the whole batch was undone.
- Other errors (403, 428, network, 5xx): every id of that batch is `error` with the error's code. Later batches still run.
- `etag_mismatch` (an old version) shows "The data has changed, reload it".

### Connecting to a table: `useBulkTable`

```tsx
const bulk = useBulkTable<Resource>({
  tableId: 'inventory.resources',     // matches the DataTable and the slot
  actions: [archive, setEnv],
  // "Select all N" and "Retry": load rows (with versions) through the list with the same filter
  loadAll: (max) => collectPages((tok) => inventoryApi.GET('/resources', { query: { q, page_size: 200, page_token: tok } }), max),
  scope,                              // the scope for the permission check
  getRowLabel: (r) => r.name,
  onDone: () => qc.invalidateQueries({ queryKey: ['inventory', 'resources'] }),
});
<ListPage tableProps={{ ...props, enableSelection: true, bulkActions: bulk.bulkActions,
  selectionResetKey: JSON.stringify(filter), totalSize: data?.total_size }} />
{bulk.element}
```

The flow: press the action, and a confirmation dialog shows the number of items, how many are dropped, the number of batches and the parameter form. While it runs, a progress bar (`role="progressbar"`) has a "Stop after the current batch" button if there is more than one batch. When it ends:

- Everything succeeded: a toast appears, the selection is cleared, `onDone` is called.
- Some failed: the result table lists each row that did not succeed (item, status, reason translated through `bulkRun.codes.<code>`). The button "Retry the N items that did not succeed" **loads those rows again first** (`reloadRows`, by default `loadAll` and then a pick by id) to get new versions, and runs again.

`bulk.start(action, rows)` runs an action on any list without a table; for example adding several members to a group.

The confirmation dialog, progress and results are in a lazy chunk (`BulkRunDialog`) with its own i18n bundle (`bulk.vi/en.json`). The shell only gains row selection and the action bar; the shell budget of ≤152 KB still holds.

### Actions contributed by a module through the slot `list.bulkActions`

```ts
// modules/inventory/bulk.ts
export const deleteArchived = defineBulkAction<Resource>({
  id: 'delete-archived',
  tables: ['inventory.resources'],   // tableId of the DataTables it applies to (core tables too, e.g. 'admin.users')
  label: 'bulk.delete',              // an i18n key in the module's namespace
  permission: 'resource:archive',    // REQUIRED for an action through the slot
  supportsFilter: true,
  appliesTo: (r) => r.status === 'archived',
  run: ({ api, idempotencyKey, ...ctx }) =>
    createTypedClient<paths>(api).POST('/resources:batchDelete', { body: batchItems(ctx), idempotencyKey }),
});
// index.ts
defineModule({ id: 'inventory', slots: { 'list.bulkActions': [deleteArchived] } });
```

`defineModule` throws a `ModuleValidationError` when an action lacks `id`, `run`, `permission` or `tables`, or has a duplicate `id`. `useBulkTable` adds slot actions (through `useBulkActionSlot(tableId)`) after the page's own actions.

### Built-in actions

| Table (`tableId`) | Actions |
|---|---|
| `admin.users` | Disable (reason, supports filter), Enable (supports filter), Resend invitation (invited users only) |
| `admin.group-members` | Remove from group (skips SCIM/IdP members). The "Add members" dialog selects several people and calls `:batchAdd` |
| `admin.role-bindings` | Revoke |
| `admin.jobs` | Cancel (queued/running jobs), Retry (failed jobs, per_item) |
| `inventory.resources` | Change environment (label `env`), Archive (reason), Delete archived permanently (through the slot) |

### Table layout

`DataTable` saves its layout (hidden/shown columns, order, widths, pins) through `useTableLayoutStore(tableId)` in webkit-core:

- The server is the source of truth, in `preferences.table_layouts[tableId]`. The server layout is applied when the table opens. If the preferences arrive late, the layout is still applied as long as the user has not changed anything.
- It saves only when the user really changes the layout. Saving is debounced by 600 ms, then sends `PATCH /me/preferences {table_layouts: {[tableId]: {...}}}`. "Reset" sends `null`.
- localStorage `wk.table.<tableId>` is only a cache for the first paint. Outside `AuthProvider` (Storybook, tests), the table uses only this cache.
- The stored format, shared by the server and the cache:
  - `columns` is the order of EVERY column known when saving.
  - `hidden` holds the columns the user hid; `pinned` holds the columns pinned left. Both are subsets of `columns`.
  - `widths` are clamped to 40–2000.
- A column that is in the code but not in `columns` (added after saving) is still SHOWN. It is inserted right after the column that precedes it in the code.
- An old payload without `hidden`: columns in `columns` are shown, missing columns are hidden.
- Column ids must match `^[A-Za-z0-9_.:-]{1,64}$`, at most 100 columns. The selection column `__select` is not saved.
- Conversion functions: `prefsToLayout` / `layoutToPrefs`.

### Tests

- Vitest: `webkit-core/src/bulk/bulk.test.ts` (splitting, both modes, items/version, `collectPages`, stopping, the slot), `webkit-ui/src/bulk.test.tsx` (Shift+click, Esc, banner, axe, layout conversion), `webkit-app/src/bulk/j2.test.tsx` (the full flow on an admin page, permissions, slot, layout to the server).
- Storybook: `Data/BulkActionBar` and `Data/DataTable › Selectable`, with axe through `npm run test:storybook-a11y`.
- E2E (fake API): `web/e2e/specs/bulk-actions.spec.ts`.
