import React, { lazy, Suspense, useCallback, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  useBulkActionSlot,
  usePermissions,
  type BulkActionDefinition,
} from '@hieunyit/webkit-core';
import type { BulkAction, TableSelection } from '@hieunyit/webkit-ui';

// Hộp xác nhận/tiến độ/kết quả nằm ở chunk riêng: chỉ tải khi người dùng bấm một action.
const BulkRunDialog = lazy(() => import('./BulkRunDialog'));

export interface UseBulkTableOptions<T extends { id: string }> {
  /** tableId của DataTable; action module góp qua slot `list.bulkActions` khớp theo id này. */
  tableId: string;
  actions?: BulkActionDefinition<T>[];
  /** Bộ lọc hiện tại của danh sách (tham số query): gửi thay ids khi chọn "tất cả N kết quả". */
  filter?: Record<string, string | string[] | undefined>;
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
  filter?: Record<string, string | string[]>;
  clear: () => void;
}

function cleanFilter(f?: Record<string, string | string[] | undefined>): Record<string, string | string[]> {
  const out: Record<string, string | string[]> = {};
  for (const [k, v] of Object.entries(f ?? {})) {
    if (v === undefined || v === '' || (Array.isArray(v) && v.length === 0)) continue;
    out[k] = v;
  }
  return out;
}

/**
 * Nối action hàng loạt (khai trong trang + module góp qua slot `list.bulkActions`) vào DataTable:
 * kiểm quyền từng action, hỏi xác nhận, chia lô ≤200, hiện tiến độ và kết quả từng dòng (thử lại dòng lỗi).
 *
 * ```tsx
 * const bulk = useBulkTable({ tableId: 'inventory.resources', actions, filter, onDone: refetch });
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

  const filterKey = JSON.stringify(cleanFilter(opts.filter));
  const bulkActions = useMemo<BulkAction<T>[]>(
    () =>
      all.map((a) => ({
        id: a.id,
        label: labelOf(a),
        icon: a.icon,
        variant: a.variant,
        supportsFilter: a.supportsFilter,
        disabledReason:
          a.permission && !hasPermission(a.permission, opts.scope)
            ? t('bulk.requiresPermission', { permission: a.permission })
            : undefined,
        onAction: (rows, ctx) =>
          setPending({
            action: a,
            label: labelOf(a),
            rows,
            selection: ctx.selection,
            filter: ctx.selection.kind === 'filter' ? (JSON.parse(filterKey) as Record<string, string | string[]>) : undefined,
            clear: ctx.clear,
          }),
      })),
    [all, hasPermission, opts.scope, t, labelOf, filterKey],
  );

  const start = useCallback(
    (action: BulkActionDefinition<T>, rows: T[]) =>
      setPending({ action, label: labelOf(action), rows, selection: { kind: 'ids', rows }, clear: () => undefined }),
    [labelOf],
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
