# Thao tác hàng loạt (bulk actions)

Chọn nhiều dòng trong bảng rồi làm một việc cho tất cả: vô hiệu hoá người dùng, gỡ thành viên, xoá phân quyền,
huỷ/chạy lại job, gắn nhãn hoặc lưu trữ tài nguyên. Backend: `go/platform/batch` + `module.Router.Batch` (J1).
Frontend: `BulkActionBar`, `defineBulkAction`, slot `list.bulkActions` (J2, phần cuối).

## Hợp đồng HTTP

`POST /<collection>:batch<Action>`, body JSON:

| Trường | Ý nghĩa |
|---|---|
| `ids` | Mảng UUID, 1-200, không trùng. |
| `filter` | Thay cho `ids`, chỉ với action khai báo (`x-batch-mode` + `filter` trong OpenAPI). Object gồm các tham số lọc của endpoint danh sách (chuỗi hoặc mảng chuỗi), chỉ những khoá trong allow-list của action (`Spec.FilterKeys`). Khoá lạ, filter rỗng hoặc giá trị enum sai đều trả 422. |
| tham số khác | Riêng từng action (`reason`, `labels`, `expires_at`...), dùng chung cho mọi id. Trường lạ là 422. |

Gửi cả `ids` và `filter`, hoặc không gửi cái nào, là 422 `validation_failed`.

**Giới hạn 200.** Quá 200 id, hoặc filter khớp quá 200 mục, trả 422 `batch_too_large` kèm `count` (số id gửi lên
hoặc số mục khớp) và `max` (200). Client chia lô theo `ids` (lấy id qua danh sách) và gửi từng lô ≤ 200.

**Chế độ** (cố định theo action, ghi ở `x-batch-mode` của operation; client không gửi):

- `all_or_nothing` (mặc định): một transaction. Mỗi id chạy trong một savepoint, để thu đủ lỗi của mọi id. Có id
  lỗi thì rollback tất cả và trả 422 `batch_failed`:
  `{"code": "batch_failed", "errors": [{"id", "code", "message"}], ...}` (schema `BatchFailedProblem`). `code` là mã
  lỗi ổn định như endpoint đơn lẻ (`permission_denied`, `not_found`, `self_action_forbidden`,
  `invalid_state_transition`, `idp_managed`, `last_super_admin`...).
- `per_item`: id lỗi bị rollback về savepoint của nó, các id khác commit. Luôn 200.

**200** (`BatchResult`): `{batch_id, mode, total, succeeded, failed, results: [{id, status: ok|error, code?, message?}]}`.

**Idempotency-Key**: middleware chung lưu và phát lại response (cùng `batch_id`, header `Idempotent-Replayed: true`).
Gửi lại cùng key với body khác là 422 `idempotency_key_reused`.

**Audit**: mỗi đối tượng một sự kiện (cùng action như endpoint đơn lẻ), mọi sự kiện của lô mang chung `batch_id`.
Tra cứu: `GET /audit-events?batch_id=<batch_id>`. Lô bị rollback không để lại sự kiện nào.

**Khoá và audit (chống deadlock)**: id được sắp xếp. `Spec.Lock` (thường là `batch.LockRows("<bảng>")`) khoá mọi
dòng đích theo thứ tự id trước khi chạy id đầu tiên. Audit của cả lô được giữ lại, rồi ghi một lần ngay trước
commit; nhờ vậy chain head của audit chỉ bị giữ trong lượt ghi cuối, giống endpoint đơn lẻ. Mục bị rollback thì
không để lại audit. Deadlock hoặc serialization failure (40P01, 40001) trả 503 `unavailable` kèm `Retry-After`;
client cứ gửi lại với cùng Idempotency-Key.

**If-Match**: không có ETag theo từng đối tượng trong lô. Mọi kiểm tra khác (trạng thái, quyền, chặn tự thao tác,
super admin) giữ nguyên.

## Phân quyền: y hệt endpoint đơn lẻ

- Route mang đúng option của endpoint đơn lẻ: `Require(perm)` toàn hệ thống, hoặc `Require(perm)` +
  `AnyScope(kind)` khi đối tượng có scope. `Router.Batch` không tự nới quyền.
- id không tồn tại được kiểm quyền toàn hệ thống trước, giống `Scoped`. Người chỉ có quyền ở vài scope nhận
  `permission_denied` chứ không nhận `not_found`, nên không dò được id nào có thật.
- Với từng id, gói kiểm `Spec.Permission` (và `Spec.MorePermissions` theo tham số) trên scope của đối tượng đó
  (`Spec.Scope`). Một quyết định cho mỗi cặp (quyền, scope).
- `Spec.Apply` gọi đúng hàm service của endpoint đơn lẻ, nên các chặn riêng (tự vô hiệu hoá mình, super admin,
  tài khoản đã ẩn danh, thành viên do IdP quản lý, chống leo thang quyền khi thêm vào nhóm, super admin cuối cùng)
  giữ nguyên, không viết lại.
- Khi việc kiểm quyền của endpoint đơn lẻ phức tạp hơn một quyền trên một scope (role binding, job), để
  `Permission` rỗng và gọi chính hàm kiểm quyền đó trong `Apply` (`prepareDeleteBinding`, `cancelJobIn`).
- Filter mode dùng đúng truy vấn của danh sách. Danh sách scope được thu theo quyền của action (vd. `resource:write`),
  không theo quyền đọc, nên "chọn tất cả" chỉ gồm những mục người dùng được phép tác động.

## Endpoint có sẵn

| Endpoint | Quyền (route / từng mục) | Chế độ | filter |
|---|---|---|---|
| `POST /users:batchDisable` `{reason}` | user:manage | all_or_nothing | có (tham số của `GET /users`) |
| `POST /users:batchEnable` | user:manage | all_or_nothing | có |
| `POST /users:batchResendInvitation` | user:manage | per_item | không |
| `POST /groups/{group_id}/members:batchAdd` `{expires_at?}` (ids là user_id) | group:manage | all_or_nothing | không |
| `POST /groups/{group_id}/members:batchRemove` | group:manage | all_or_nothing | không |
| `POST /role-bindings:batchDelete` | member:manage trên scope của từng binding; gỡ super admin cần super admin + step-up | all_or_nothing | không |
| `POST /jobs:batchCancel` | người tạo job hoặc system:manage (job không thấy được là not_found) | all_or_nothing | không |
| `POST /jobs:batchRetry` | system:manage | per_item | không |
| `POST /resources:batchUpdate` `{labels?, status?: archived, reason?}` | resource:write (+ resource:archive khi lưu trữ) trên scope từng tài nguyên | all_or_nothing | có |
| `POST /resources:batchDelete` (chỉ tài nguyên archived) | resource:archive trên scope từng tài nguyên | all_or_nothing | có |

`labels` của `:batchUpdate` là merge patch (null xoá nhãn). Lưu trữ hàng loạt dùng đúng phép sửa của `:archive`.

## Viết bulk action cho module

1. Tách phần "làm trên một đối tượng trong tx" của handler đơn lẻ thành một hàm. Ví dụ `deleteIn(ctx, tx, id)`
   trả về `*module.Change`, hoặc `disableUserIn(ctx, tx, id, ...)` tự audit. Handler đơn lẻ gọi lại hàm này.
2. Khai báo route:

```go
r.Batch("/resources:batchUpdate", m.handleBatchUpdate, module.Require("resource:write"), module.AnyScope(scopeKind))

func (m *InventoryModule) handleBatchUpdate(w http.ResponseWriter, r *http.Request) {
	batch.Handler(batch.Spec[batchUpdateParams]{
		Deps:            func() module.Deps { return m.deps },
		Permission:      "resource:write",
		MorePermissions: func(p *batchUpdateParams) []string { /* resource:archive khi lưu trữ */ },
		Scope:           m.batchScopes,                   // func(ctx, tx, ids) (map[id]*ScopeRef, error)
		Filter:          m.batchFilter("resource:write"), // nil = chỉ nhận ids
		Validate:        func(p *batchUpdateParams) []apierr.FieldError { ... }, // một lần, trước mọi id
		Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, p *batchUpdateParams) (*module.Change, error) {
			// cùng phép sửa với PATCH / :archive, trên dòng khoá trong tx; trả Change để audit (batch_id tự gắn)
		},
	})(w, r)
}
```

3. `Apply` trả `*apierr.Error` (4xx) là lỗi của id đó. Lỗi khác (DB, bug) huỷ cả request với 500.
4. Khai `Lock` (khoá dòng đích theo thứ tự id). Khai `Finish` nếu cần một việc chung cho cả lô, ví dụ một thông
   báo tóm tắt thay vì mỗi mục một thông báo (`:batchAdd` thành viên nhóm). Việc ngoài DB (gửi email) phải gọi qua `batch.AfterCommit(ctx, fn)`. Hàm này chỉ chạy sau khi lô đã commit, và
   không chạy cho id bị rollback.
5. Filter mode: `batch.FilterFunc(ctx, q url.Values, limit)` trả về id (≤ limit) và tổng số khớp. Dùng lại truy
   vấn của danh sách, ví dụ `pagination.RunList` với `ListSource` của danh sách, đổi sang quyền của action.
6. OpenAPI: khai báo operation với `x-batch-mode`, `Idempotency-Key`, body có `ids: BatchIds` (và
   `filter: BatchFilter` + `oneOf required ids|filter` nếu nhận filter), 200 `BatchOk`. Lỗi 422 của module viết
   `oneOf [Problem, BatchFailedProblem]` (core dùng `responses/BatchFailed`). Xem
   `examples/inventory/api/inventory.openapi.yaml`.
7. Test: lô trộn id được phép và bị cấm, kiểm 422 `batch_failed` và không có gì thay đổi. Thêm cap 201 id,
   replay `Idempotency-Key`, `batch_id` trong audit, và filter mode nếu có. Xem `examples/inventory/j1_test.go`.

## Bố cục bảng lưu trên server

Không có endpoint riêng. Bố cục lưu trong `PATCH /me/preferences {"table_layouts": {"<khoá bảng>": TableLayoutConfig | null}}`
(merge patch: chỉ đụng khoá gửi lên, null xoá). Server kiểm tra:

- tối đa 50 bảng; khoá bảng `^[A-Za-z0-9][A-Za-z0-9_.:-]{0,99}$`;
- mỗi bảng chỉ có `columns` (bắt buộc: thứ tự MỌI cột biết lúc lưu), `hidden` (cột ẩn), `widths`, `pinned`; `hidden` và `pinned` phải nằm trong `columns`. Cột có trong code mà không có trong `columns` (thêm sau) hiện mặc định; vắng `hidden` = mọi cột trong `columns` đều hiện;
- tối đa 100 cột, id cột `^[A-Za-z0-9_.:-]{1,64}$`, không trùng;
- độ rộng là số nguyên 40-2000;
- cả `table_layouts` tối đa 32 KB, quá thì 413.

Vi phạm là 422 `validation_failed` với pointer `/table_layouts/<khoá>/...`.

## Frontend

Ba lớp, đều opt-in, bảng cũ không đổi hành vi nếu không bật `enableSelection`:

| Lớp | Gói | Việc |
|---|---|---|
| `DataTable` + `BulkActionBar` | `@hieunyit/webkit-ui` | Ô chọn, chọn cả trang, Shift+click, Esc, banner "chọn tất cả N", thanh thao tác dính đáy |
| `defineBulkAction`, `runBulk`, slot `list.bulkActions` | `@hieunyit/webkit-core` | Khai báo action, chia lô ≤200, chuẩn hoá kết quả hai chế độ |
| `useBulkTable` | `@hieunyit/webkit-app` | Nối action vào bảng: kiểm quyền, hộp xác nhận, tiến độ, kết quả từng dòng, thử lại |

### Chọn dòng (DataTable)

- `enableSelection` thêm cột ô chọn. Ô tiêu đề chọn hoặc bỏ cả trang, và ở trạng thái `indeterminate` khi trang chỉ chọn một phần.
- Shift+click (hoặc Shift+Space) chọn hoặc bỏ cả dải, tính từ dòng bấm trước đó.
- Esc, khi focus nằm trong bảng hoặc trên thanh, sẽ bỏ chọn. Esc trong ô nhập (sửa inline, tìm kiếm) không bị bắt.
- Lựa chọn giữ qua các trang, vì nó là danh sách dòng đã tải. Đổi `selectionResetKey` sẽ bỏ chọn; truyền chuỗi bộ lọc hiện tại vào đây.
- Banner "Chọn tất cả N kết quả khớp bộ lọc" chỉ hiện khi đủ cả ba điều kiện: đã chọn đủ trang, `totalSize` lớn hơn số đã chọn, và có ít nhất một action `supportsFilter`. Khi đó lựa chọn là `{kind: 'filter', count}`. Action không hỗ trợ lọc bị khoá, kèm lý do "Chỉ áp dụng cho các dòng đã tải". Nếu không có action nào hỗ trợ lọc, việc chọn chỉ giới hạn trong các id đã tải.
- `BulkActionBar` có `role="toolbar"`, số lượng đọc qua `aria-live`. Nút thiếu quyền vẫn hiện nhưng bị khoá, lý do in ngay cạnh để người dùng bàn phím hay trình đọc màn hình cũng thấy. Dùng riêng được: `<BulkActionBar count actions onClear />`.
- `getRowLabel(row)` đặt nhãn cho ô chọn (`Chọn dòng <nhãn>`) và cho bảng kết quả.

### Khai báo action

```ts
import { batchTarget, defineBulkAction } from '@hieunyit/webkit-core';

const archive = defineBulkAction<Resource, { reason: string }>({
  id: 'archive',
  label: t('bulk.archive'),          // chuỗi đã dịch (trong trang) hoặc key i18n của module (qua slot)
  icon: Archive,
  permission: 'resource:archive',    // thiếu quyền → nút khoá + lý do
  mode: 'all_or_nothing',            // chỉ để mô tả; client xử lý được cả hai chế độ
  variant: 'danger',
  supportsFilter: true,              // nhận "tất cả N kết quả" → gửi {filter}
  appliesTo: (r) => r.status === 'active', // dòng không phù hợp bị bỏ trước khi gửi (hộp xác nhận báo số)
  confirm: { requireText: 'ARCHIVE' }, // false = chạy ngay; mặc định true
  initialParams: { reason: '' },
  paramsForm: ({ value, onChange }) => <Input value={value.reason} onChange={(e) => onChange({ reason: e.target.value })} />,
  validateParams: (p) => (p.reason.trim() ? undefined : t('bulk.reasonRequired')),
  run: ({ ids, rows, filter, params, idempotencyKey }) =>
    inventoryApi.POST('/resources:batchUpdate', {
      body: { ...batchTarget({ ids, filter }), status: 'archived', reason: params.reason },
      idempotencyKey,
    }),
});
```

`run` gửi một lô (tối đa 200 id) qua typed client. Chỉ cần trả về body (hoặc để client tự ném `ApiError`); phần còn lại `runBulk` lo:

- Chia lô theo `BULK_CHUNK_SIZE = 200`, gửi tuần tự. Mỗi lô có `Idempotency-Key` riêng; lần thử lại dùng key mới.
- 2xx có `results[]` (chế độ per_item): mỗi id mang `ok` hoặc `error`. Không có `results` (204): mọi id coi là ok.
- 422 có `errors[]` (`batch_failed`): mỗi id được gán lỗi theo `id`, hoặc theo `pointer` dạng `/ids/N`, `/items/N`, hoặc theo `failed_ids`. Các id còn lại của lô là `skipped` (`rolled_back`), vì cả lô đã bị hoàn tác.
- Lỗi khác (403, mạng, 5xx): mọi id của lô đó là `error` với mã của lỗi. Các lô sau vẫn chạy.
- Chạy theo bộ lọc chỉ gửi một request `{filter}`. Nếu server trả `batch_too_large`, hộp kết quả báo số khớp `count` và giới hạn `max`, rồi gợi ý thu hẹp bộ lọc hoặc chọn theo trang.

### Nối vào bảng: `useBulkTable`

```tsx
const bulk = useBulkTable<Resource>({
  tableId: 'inventory.resources',     // khớp DataTable và slot
  actions: [archive, setEnv],
  filter: { q, label: env ? `env:${env}` : undefined }, // = BatchFilter khi "chọn tất cả N"
  scope,                              // phạm vi kiểm quyền
  getRowLabel: (r) => r.name,
  onDone: () => qc.invalidateQueries({ queryKey: ['inventory', 'resources'] }),
});
<ListPage tableProps={{ ...props, enableSelection: true, bulkActions: bulk.bulkActions,
  selectionResetKey: JSON.stringify(filter), totalSize: data?.total_size }} />
{bulk.element}
```

Luồng chạy: bấm action, rồi hộp xác nhận hiện số mục, số mục bị bỏ, số lô và form tham số. Khi chạy, thanh tiến độ (`role="progressbar"`) có nút "Dừng sau lô hiện tại" nếu có hơn một lô. Xong thì:

- Tất cả thành công: hiện toast, bỏ chọn, gọi `onDone`.
- Có lỗi: bảng kết quả liệt kê từng dòng chưa thành công (mục, trạng thái, lý do đã dịch theo `bulkRun.codes.<code>`). Nút "Thử lại N mục chưa thành công" chạy lại đúng các dòng đó.

`bulk.start(action, rows)` chạy một action trên danh sách bất kỳ mà không cần bảng; ví dụ thêm nhiều thành viên vào nhóm.

Hộp xác nhận, tiến độ và kết quả nằm trong một chunk lười (`BulkRunDialog`) kèm bundle i18n riêng (`bulk.vi/en.json`). Shell chỉ thêm phần chọn dòng và thanh thao tác; ngân sách shell ≤152 KB vẫn giữ được.

### Module góp action qua slot `list.bulkActions`

```ts
// modules/inventory/bulk.ts
export const deleteArchived = defineBulkAction<Resource>({
  id: 'delete-archived',
  tables: ['inventory.resources'],   // tableId của các DataTable áp dụng (bảng lõi cũng được, vd. 'admin.users')
  label: 'bulk.delete',              // key i18n trong namespace của module
  permission: 'resource:archive',    // BẮT BUỘC với action qua slot
  supportsFilter: true,
  appliesTo: (r) => r.status === 'archived',
  run: ({ api, idempotencyKey, ...ctx }) =>
    createTypedClient<paths>(api).POST('/resources:batchDelete', { body: batchTarget(ctx), idempotencyKey }),
});
// index.ts
defineModule({ id: 'inventory', slots: { 'list.bulkActions': [deleteArchived] } });
```

`defineModule` báo `ModuleValidationError` khi action thiếu `id`, `run`, `permission` hay `tables`, hoặc có `id` trùng. `useBulkTable` tự gộp action qua slot (dùng `useBulkActionSlot(tableId)`) vào sau action của trang.

### Action có sẵn

| Bảng (`tableId`) | Action |
|---|---|
| `admin.users` | Vô hiệu hoá (lý do, có lọc), Bật lại (có lọc), Gửi lại lời mời (chỉ người được mời) |
| `admin.group-members` | Gỡ khỏi nhóm (bỏ qua thành viên SCIM/IdP). Hộp "Thêm thành viên" chọn nhiều người và gọi `:batchAdd` |
| `admin.role-bindings` | Thu hồi |
| `admin.jobs` | Huỷ (job queued/running), Chạy lại (job failed, per_item) |
| `inventory.resources` | Đổi môi trường (nhãn `env`), Lưu trữ (lý do), Xoá hẳn đã lưu trữ (qua slot) |

### Bố cục bảng

`DataTable` tự lưu bố cục (cột ẩn/hiện, thứ tự, độ rộng, ghim) qua `useTableLayoutStore(tableId)` của webkit-core:

- Server là nguồn chuẩn, lưu ở `preferences.table_layouts[tableId]`. Bố cục server được áp khi bảng mở. Nếu tuỳ chọn về muộn, bố cục vẫn được áp, miễn người dùng chưa đổi gì.
- Chỉ lưu khi người dùng thật sự đổi bố cục. Việc lưu được debounce 600 ms rồi gửi `PATCH /me/preferences {table_layouts: {[tableId]: {...}}}`. "Đặt lại" gửi `null`.
- localStorage `wk.table.<tableId>` chỉ là cache để vẽ ngay. Ngoài `AuthProvider` (Storybook, test), bảng chỉ dùng cache này.
- Dạng lưu, dùng chung cho server và cache:
  - `columns` là thứ tự của MỌI cột biết lúc lưu.
  - `hidden` là các cột người dùng ẩn; `pinned` là các cột ghim trái. Cả hai đều là tập con của `columns`.
  - `widths` được kẹp vào khoảng 40–2000.
- Cột có trong code nhưng không có trong `columns` (thêm sau khi lưu) vẫn HIỆN. Nó được chèn ngay sau cột đứng trước nó trong code.
- Payload cũ không có `hidden`: cột trong `columns` hiện, cột vắng mặt bị ẩn.
- Id cột phải khớp `^[A-Za-z0-9_.:-]{1,64}$`, tối đa 100 cột. Cột chọn `__select` không được lưu.
- Hàm chuyển đổi: `prefsToLayout` / `layoutToPrefs`.

### Kiểm thử

- Vitest: `webkit-core/src/bulk/bulk.test.ts` (chia lô, hai chế độ, filter, dừng, slot), `webkit-ui/src/bulk.test.tsx` (Shift+click, Esc, banner, axe, chuyển bố cục), `webkit-app/src/bulk/j2.test.tsx` (luồng đầy đủ trên trang admin, quyền, slot, bố cục lên server).
- Storybook: `Data/BulkActionBar` và `Data/DataTable › Selectable`, có axe qua `npm run test:storybook-a11y`.
- E2E (API giả): `web/e2e/specs/bulk-actions.spec.ts`.
