import React, { lazy, Suspense, useCallback, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  BULK_RESOLVE_MAX,
  useBulkActionSlot,
  usePermissions,
  type BulkActionDefinition,
  type BulkLoadResult,
} from '@hieunyit/webkit-core';
import type { BulkAction, TableSelection } from '@hieunyit/webkit-ui';
import { usePermissionName } from '../pages/admin/rbac/permissions';

// Hộp xác nhận/tiến độ/kết quả nằm ở chunk riêng: chỉ tải khi người dùng bấm một action.
const BulkRunDialog = lazy(() => import('./BulkRunDialog'));

export interface UseBulkTableOptions<T extends { id: string }> {
  /** tableId của DataTable; action module góp qua slot `list.bulkActions` khớp theo id này. */
  tableId: string;
  actions?: BulkActionDefinition<T>[];
  /**
   * Tải mọi dòng khớp bộ lọc hiện tại của danh sách (kèm version), tối đa `max` — thường là
   * `(max) => collectPages((tok) => api.GET('/users', {query: {...filter, page_size: 200, page_token: tok}}), max)`.
   * Bật "chọn tất cả N kết quả" cho action `supportsFilter` (server không nhận filter vì filter không mang version,
   * spec 5.1) và dùng để tải lại dòng trước khi "Thử lại" (version mới).
   */
  loadAll?: (max: number) => Promise<BulkLoadResult<T>>;
  /** Tải lại các dòng (version mới) trước khi thử lại; mặc định dùng `loadAll` rồi lấy theo id. */
  reloadRows?: (rows: T[]) => Promise<T[]>;
  /** Phạm vi kiểm quyền (vd. scope khách hàng). */
  scope?: string | null;
  getRowLabel?: (row: T) => string;
  /** Gọi sau mỗi lần chạy có ít nhất một mục thành công (vd. invalidate query). */
  onDone?: () => void;
}

export interface PendingBulk<T> {
  action: BulkActionDefinition<T>;
  label: string;
  rows: T[];
  selection: TableSelection<T>;
  /** Có khi người dùng chọn "tất cả N kết quả": tải các dòng (kèm version) trước khi chạy. */
  loadAll?: (max: number) => Promise<BulkLoadResult<T>>;
  /** Tải lại dòng trước khi thử lại (version mới); vắng thì thử lại với dòng cũ. */
  reloadRows?: (rows: T[]) => Promise<T[]>;
  clear: () => void;
}

/**
 * Nối action hàng loạt (khai trong trang + module góp qua slot `list.bulkActions`) vào DataTable:
 * kiểm quyền từng action, hỏi xác nhận, chia lô ≤200, hiện tiến độ và kết quả từng dòng (thử lại dòng lỗi).
 *
 * ```tsx
 * const bulk = useBulkTable({ tableId: 'inventory.resources', actions, loadAll, onDone: refetch });
 * <ListPage tableProps={{ ...props, enableSelection: true, bulkActions: bulk.bulkActions }} />
 * {bulk.element}
 * ```
 */
export function useBulkTable<T extends { id: string }>(opts: UseBulkTableOptions<T>): {
  bulkActions: BulkAction<T>[];
  element: React.ReactNode;
  /** Chạy một action trên danh sách dòng bất kỳ (không qua bảng), vd. thêm nhiều thành viên. */
  start: (action: BulkActionDefinition<T>, rows: T[]) => void;
} {
  const { t } = useTranslation('core');
  const permissionName = usePermissionName();
  const { hasPermission } = usePermissions();
  const slotActions = useBulkActionSlot(opts.tableId);
  const [pending, setPending] = useState<PendingBulk<T> | null>(null);

  const labelOf = useCallback(
    (a: BulkActionDefinition<T> & { moduleId?: string }) =>
      a.moduleId ? t(a.label, { ns: [a.moduleId, 'core'], defaultValue: a.label }) : a.label,
    [t],
  );

  const all = useMemo(
    () => [...(opts.actions ?? []), ...(slotActions as Array<BulkActionDefinition<T> & { moduleId: string }>)],
    [opts.actions, slotActions],
  );

  const { loadAll, reloadRows: reloadOpt } = opts;
  const reloadRows = useMemo<((rows: T[]) => Promise<T[]>) | undefined>(() => {
    if (reloadOpt) return reloadOpt;
    if (!loadAll) return undefined;
    return async (rows: T[]) => {
      const fresh = new Map((await loadAll(BULK_RESOLVE_MAX)).rows.map((r) => [r.id, r]));
      // Dòng không còn trong danh sách giữ bản cũ: server sẽ báo lỗi của nó (not_found, precondition_failed).
      return rows.map((r) => fresh.get(r.id) ?? r);
    };
  }, [loadAll, reloadOpt]);
  const bulkActions = useMemo<BulkAction<T>[]>(
    () =>
      all.map((a) => ({
        id: a.id,
        label: labelOf(a),
        icon: a.icon,
        variant: a.variant,
        supportsFilter: Boolean(a.supportsFilter && loadAll),
        disabledReason:
          a.permission && !hasPermission(a.permission, opts.scope)
            ? t('bulk.requiresPermission', { permission: permissionName(a.permission) })
            : undefined,
        onAction: (rows, ctx) =>
          setPending({
            action: a,
            label: labelOf(a),
            rows,
            selection: ctx.selection,
            loadAll: ctx.selection.kind === 'filter' && a.supportsFilter ? loadAll : undefined,
            reloadRows,
            clear: ctx.clear,
          }),
      })),
    [all, hasPermission, opts.scope, t, labelOf, loadAll, reloadRows, permissionName],
  );

  const start = useCallback(
    (action: BulkActionDefinition<T>, rows: T[]) =>
      setPending({ action, label: labelOf(action), rows, selection: { kind: 'ids', rows }, reloadRows, clear: () => undefined }),
    [labelOf, reloadRows],
  );

  const element = pending ? (
    <Suspense fallback={null}>
      <BulkRunDialog
        pending={pending as unknown as PendingBulk<{ id: string }>}
        getRowLabel={opts.getRowLabel as ((row: { id: string }) => string) | undefined}
        onClose={() => setPending(null)}
        onDone={opts.onDone}
      />
    </Suspense>
  ) : null;

  return { bulkActions, element, start };
}
