import React, { useEffect, useMemo, useRef, useState } from 'react';
import type {
  ColumnDef,
  ColumnOrderState,
  ColumnPinningState,
  ColumnSizingState,
  Updater,
  VisibilityState,
} from '@tanstack/react-table';
import { readTableLayoutCache, useTableLayoutStore, writeTableLayoutCache } from '@hieunyit/webkit-core';
import {
  SELECT_COL,
  columnIds,
  defaultVisibility,
  isLayout,
  layoutToPrefs,
  prefsToLayout,
  type TableColumnPrefs,
} from './dataTableLayout';

const SAVE_DEBOUNCE_MS = 600;

/** Column visibility/order/width/pinning: initial value, server layout, debounced persistence and reset. */
export function useColumnState<T>({
  tableId,
  columns,
  enableSelection,
  initialPrefs,
  onPrefsChange,
}: {
  tableId: string;
  columns: ColumnDef<T, any>[];
  enableSelection: boolean;
  initialPrefs: TableColumnPrefs | undefined;
  onPrefsChange: ((tableId: string, prefs: TableColumnPrefs) => void) | undefined;
}) {
  const layoutStore = useTableLayoutStore(tableId);
  const allIds = useMemo(
    () => (enableSelection ? [SELECT_COL, ...columnIds(columns)] : columnIds(columns)),
    [columns, enableSelection],
  );
  const serverLayout = layoutStore?.layout;
  const saved = useMemo<TableColumnPrefs | undefined>(
    () =>
      initialPrefs ??
      (() => {
        // Cache cục bộ cùng dạng với server (TableLayoutConfig); dạng cũ bị bỏ qua.
        const layout = serverLayout ?? readTableLayoutCache<unknown>(tableId);
        return isLayout(layout) ? layoutToPrefs(layout, allIds) : undefined;
      })(),
    // Chỉ tính lúc mount; bố cục server về sau được áp ở effect bên dưới.
    // eslint-disable-next-line react-hooks/exhaustive-deps -- mount-time defaults only; a later server layout is applied by the effect below
    [initialPrefs, tableId],
  );

  const [columnVisibility, setColumnVisibilityRaw] = useState<VisibilityState>(() => saved?.visibility ?? defaultVisibility(columns));
  const [columnOrder, setColumnOrderRaw] = useState<ColumnOrderState>(saved?.order ?? []);
  const [columnSizing, setColumnSizingRaw] = useState<ColumnSizingState>(saved?.sizing ?? {});
  const [columnPinning, setColumnPinningRaw] = useState<ColumnPinningState>(
    saved?.pinning ?? { left: [], right: [] },
  );
  // dirty = người dùng đã đổi bố cục ở phiên này → mới lưu lên server, và không bị bố cục server ghi đè.
  const dirty = useRef(false);
  const touch = <S,>(set: React.Dispatch<React.SetStateAction<S>>) =>
    (u: Updater<S>) => {
      dirty.current = true;
      set(u as React.SetStateAction<S>);
    };
  const setColumnVisibility = touch(setColumnVisibilityRaw);
  const setColumnOrder = touch(setColumnOrderRaw);
  const setColumnSizing = touch(setColumnSizingRaw);
  const setColumnPinning = touch(setColumnPinningRaw);

  // Tuỳ chọn server về sau khi bảng đã vẽ (lần tải đầu): áp nếu người dùng chưa đổi gì.
  const appliedServer = useRef(Boolean(serverLayout));
  useEffect(() => {
    if (!serverLayout || appliedServer.current || dirty.current || initialPrefs) return;
    appliedServer.current = true;
    const p = layoutToPrefs(serverLayout, allIds);
    setColumnVisibilityRaw(p.visibility ?? {});
    setColumnOrderRaw(p.order ?? []);
    setColumnSizingRaw(p.sizing ?? {});
    setColumnPinningRaw(p.pinning ?? { left: [], right: [] });
  }, [serverLayout, allIds, initialPrefs]);

  const saveTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  const storeSave = layoutStore?.save;
  useEffect(() => {
    const next: TableColumnPrefs = {
      visibility: columnVisibility,
      order: columnOrder,
      sizing: columnSizing,
      pinning: columnPinning,
    };
    onPrefsChange?.(tableId, next);
    if (!dirty.current) return;
    const layout = prefsToLayout(next, allIds);
    writeTableLayoutCache(tableId, layout);
    if (!storeSave) return;
    if (saveTimer.current) clearTimeout(saveTimer.current);
    saveTimer.current = setTimeout(() => void storeSave(layout), SAVE_DEBOUNCE_MS);
  }, [tableId, columnVisibility, columnOrder, columnSizing, columnPinning, onPrefsChange, storeSave, allIds]);
  useEffect(() => () => {
    if (saveTimer.current) clearTimeout(saveTimer.current);
  }, []);

  const resetLayout = () => {
    dirty.current = false;
    if (saveTimer.current) clearTimeout(saveTimer.current);
    setColumnVisibilityRaw(defaultVisibility(columns));
    setColumnOrderRaw([]);
    setColumnSizingRaw({});
    setColumnPinningRaw({ left: [], right: [] });
    writeTableLayoutCache(tableId, null);
    void storeSave?.(null);
  };

  return {
    columnVisibility,
    columnOrder,
    columnSizing,
    columnPinning,
    setColumnVisibility,
    setColumnOrder,
    setColumnSizing,
    setColumnPinning,
    resetLayout,
  };
}
