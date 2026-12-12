// Action hàng loạt góp qua slot `list.bulkActions` (J): khai một lần trong defineModule, DataTable có
// tableId khớp `tables` tự hiện nút (kiểm quyền, xác nhận, chia lô ≤200, kết quả từng dòng do shell lo).
// Xoá sửa đối tượng đã có: gửi items [{id, version}] (`batchItems`), version lấy từ dòng danh sách (spec 5.1).
import { batchItems, createTypedClient, defineBulkAction } from '@hieunyit/webkit-core';
import type { components, paths } from './api/schema';

type Resource = components['schemas']['Resource'];

/** Xoá hẳn tài nguyên ĐÃ LƯU TRỮ (server từ chối tài nguyên còn active: invalid_state_transition). */
export const deleteArchivedResources = defineBulkAction<Resource>({
  id: 'delete-archived',
  tables: ['inventory.resources'],
  label: 'bulk.delete', // key i18n trong namespace "inventory"
  permission: 'resource:archive',
  variant: 'danger',
  supportsFilter: true,
  appliesTo: (r) => r.status === 'archived',
  confirm: { requireText: 'DELETE' },
  run: ({ api, idempotencyKey, ...ctx }) =>
    createTypedClient<paths>(api).POST('/resources:batchDelete', { body: batchItems(ctx), idempotencyKey }),
});
