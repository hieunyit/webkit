import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { ColumnDef, RowSelectionState } from '@tanstack/react-table';
import type { useTranslation } from 'react-i18next';
import { Checkbox } from './primitives';
import { SELECT_COL } from './dataTableLayout';

/** Row selection across pages, "all matching the filter" mode and shift-range selection. */
export function useTableSelection<T extends { id: string }>(data: T[], selectionResetKey: string | undefined) {
  const [selected, setSelected] = useState<Map<string, T>>(() => new Map());
  const [allMatching, setAllMatching] = useState(false);
  const lastClicked = useRef<number | null>(null);
  const currentPageRows = useRef<T[]>(data);
  const pageAllSelectedRef = useRef(false);
  const clearSelection = useCallback(() => {
    setSelected(new Map());
    setAllMatching(false);
    lastClicked.current = null;
  }, []);
  useEffect(() => {
    clearSelection();
  }, [selectionResetKey, clearSelection]);

  const togglePage = () => {
    setAllMatching(false);
    setSelected((prev) => {
      const next = new Map(prev);
      if (pageAllSelectedRef.current) for (const r of currentPageRows.current) next.delete(r.id);
      else for (const r of currentPageRows.current) next.set(r.id, r);
      return next;
    });
  };

  const toggleRow = (rowId: string, shift: boolean) => {
    const visibleRows = currentPageRows.current;
    const index = visibleRows.findIndex((r) => r.id === rowId);
    const row = visibleRows[index];
    if (!row || index < 0) return;
    const wasMatching = allMatching;
    // Đọc mốc trước khi cập nhật: updater của setState chạy muộn hơn dòng gán lastClicked bên dưới.
    const anchor = shift ? lastClicked.current : null;
    const from = anchor !== null ? Math.min(anchor, index) : index;
    const to = anchor !== null ? Math.max(anchor, index) : index;
    setAllMatching(false);
    setSelected((prev) => {
      const next = new Map(prev);
      if (wasMatching) for (const r of visibleRows) next.set(r.id, r);
      const target = !(wasMatching || prev.has(row.id));
      for (let i = from; i <= to; i++) {
        const r = visibleRows[i];
        if (!r) continue;
        if (target) next.set(r.id, r);
        else next.delete(r.id);
      }
      return next;
    });
    lastClicked.current = index;
  };


  const rowSelection = useMemo<RowSelectionState>(() => {
    const out: RowSelectionState = {};
    for (const r of data) if (allMatching || selected.has(r.id)) out[r.id] = true;
    return out;
  }, [data, selected, allMatching]);

  const selectedRows = useMemo(() => [...selected.values()], [selected]);

  return {
    selected,
    selectedRows,
    allMatching,
    setAllMatching,
    clearSelection,
    togglePage,
    toggleRow,
    rowSelection,
    lastClicked,
    currentPageRows,
    pageAllSelectedRef,
  };
}

/** The checkbox column. Its render functions keep one identity and read the latest state from `sel`. */
export function useSelectColumn<T extends { id: string }>(initial: {
  togglePage: () => void;
  toggleRow: (rowId: string, shift: boolean) => void;
  t: ReturnType<typeof useTranslation<'core'>>['t'];
  getRowLabel: ((row: T) => string) | undefined;
}) {
  // Hàm vẽ cột chọn phải giữ nguyên danh tính (flexRender coi hàm là component: đổi hàm = mount lại ô,
  // mất focus/click đang diễn ra). Trạng thái mới nhất đọc qua ref.
  const sel = useRef({ ...initial, pageAllSelected: false, pageSomeSelected: false });
  const selectCol = useMemo<ColumnDef<T, any>>(
    () => ({
      id: SELECT_COL,
      size: 40,
      enableHiding: false,
      enableSorting: false,
      enableResizing: false,
      header: () => (
        <Checkbox
          ref={(el) => {
            if (el) el.indeterminate = sel.current.pageSomeSelected;
          }}
          aria-label={sel.current.t('bulk.selectPage')}
          checked={sel.current.pageAllSelected}
          onChange={() => sel.current.togglePage()}
        />
      ),
      cell: ({ row }) => (
        <Checkbox
          aria-label={sel.current.t('bulk.selectRow', { label: sel.current.getRowLabel?.(row.original) ?? row.original.id })}
          checked={row.getIsSelected()}
          onChange={() => undefined}
          onClick={(e) => {
            e.stopPropagation();
            sel.current.toggleRow(row.original.id, e.shiftKey);
          }}
          onKeyDown={(e) => {
            // Space đã được trình duyệt chuyển thành click; Shift+Space vẫn chọn dải.
            if (e.key === ' ' && e.shiftKey) {
              e.preventDefault();
              sel.current.toggleRow(row.original.id, true);
            }
          }}
          data-row-index={row.index}
        />
      ),
    }),
    [],
  );
  return { selectCol, sel };
}
