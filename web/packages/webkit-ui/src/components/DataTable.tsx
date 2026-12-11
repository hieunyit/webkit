import React, { useEffect, useMemo, useState } from 'react';
import {
  flexRender,
  getCoreRowModel,
  useReactTable,
  type ColumnDef,
  type ColumnOrderState,
  type ColumnPinningState,
  type ColumnSizingState,
  type RowSelectionState,
  type VisibilityState,
} from '@tanstack/react-table';
import {
  AlignJustify,
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  Columns,
  Download,
  Pin,
  PinOff,
  X,
} from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '../lib/cn';
import { Button, Checkbox, Input, Select } from './primitives';
import { DataRegion } from './DataStates';

export interface TableColumnPrefs {
  visibility?: VisibilityState;
  order?: ColumnOrderState;
  sizing?: ColumnSizingState;
  pinning?: ColumnPinningState;
}

export interface BulkAction<T> {
  id: string;
  label: string;
  variant?: 'primary' | 'secondary' | 'outline' | 'ghost' | 'danger';
  disabledReason?: string;
  onAction: (rows: T[]) => void | Promise<void>;
}

export interface DataTableProps<T extends { id: string }> {
  tableId: string;
  data: T[];
  columns: ColumnDef<T, any>[];
  isLoading?: boolean;
  error?: unknown;
  isForbidden?: boolean;
  requiredPermission?: string;
  scope?: string | null;
  filtered?: boolean;
  onRetry?: () => void;
  onCreate?: () => void;
  createLabel?: string;
  onClearFilters?: () => void;
  enableSelection?: boolean;
  bulkActions?: BulkAction<T>[];
  orderBy?: string;
  onOrderByChange?: (nextOrderBy: string) => void;
  pageSize?: number;
  onPageSizeChange?: (size: number) => void;
  hasPrevPage?: boolean;
  hasNextPage?: boolean;
  onPrevPage?: () => void;
  onNextPage?: () => void;
  totalSize?: number;
  onExportCsv?: () => void | Promise<void>;
  initialPrefs?: TableColumnPrefs;
  onPrefsChange?: (tableId: string, prefs: TableColumnPrefs) => void;
  onRowClick?: (row: T) => void;
  onInlineEdit?: (row: T, columnId: string, value: string) => Promise<void>;
  toolbarLeft?: React.ReactNode;
  /** Phần tử đặt bên phải toolbar, trước các nút Xuất CSV/cột/mật độ (ví dụ "Bộ lọc đã lưu"). */
  toolbarRight?: React.ReactNode;
}

function loadLocalPrefs(tableId: string): TableColumnPrefs | undefined {
  if (typeof window === 'undefined') return undefined;
  try {
    const raw = window.localStorage.getItem(`wk.table.${tableId}`);
    return raw ? (JSON.parse(raw) as TableColumnPrefs) : undefined;
  } catch {
    return undefined;
  }
}

function saveLocalPrefs(tableId: string, prefs: TableColumnPrefs): void {
  if (typeof window === 'undefined') return;
  try {
    window.localStorage.setItem(`wk.table.${tableId}`, JSON.stringify(prefs));
  } catch {
    // Ignore storage quota errors
  }
}

export function DataTable<T extends { id: string }>({
  tableId,
  data,
  columns,
  isLoading = false,
  error,
  isForbidden,
  requiredPermission,
  scope,
  filtered,
  onRetry,
  onCreate,
  createLabel,
  onClearFilters,
  enableSelection = false,
  bulkActions = [],
  orderBy,
  onOrderByChange,
  pageSize = 50,
  onPageSizeChange,
  hasPrevPage = false,
  hasNextPage = false,
  onPrevPage,
  onNextPage,
  totalSize,
  onExportCsv,
  initialPrefs,
  onPrefsChange,
  onRowClick,
  onInlineEdit,
  toolbarLeft,
  toolbarRight,
}: DataTableProps<T>) {
  const { t } = useTranslation('core');
  const saved = useMemo(() => initialPrefs ?? loadLocalPrefs(tableId), [initialPrefs, tableId]);

  const [columnVisibility, setColumnVisibility] = useState<VisibilityState>(
    saved?.visibility ?? {},
  );
  const [columnOrder, setColumnOrder] = useState<ColumnOrderState>(saved?.order ?? []);
  const [columnSizing, setColumnSizing] = useState<ColumnSizingState>(saved?.sizing ?? {});
  const [columnPinning, setColumnPinning] = useState<ColumnPinningState>(
    saved?.pinning ?? { left: [], right: [] },
  );
  const [rowSelection, setRowSelection] = useState<RowSelectionState>({});
  const [showColumnMenu, setShowColumnMenu] = useState(false);
  const [compactDensity, setCompactDensity] = useState(false);
  const [editingCell, setEditingCell] = useState<{ rowId: string; colId: string; value: string } | null>(null);

  useEffect(() => {
    const next: TableColumnPrefs = {
      visibility: columnVisibility,
      order: columnOrder,
      sizing: columnSizing,
      pinning: columnPinning,
    };
    saveLocalPrefs(tableId, next);
    onPrefsChange?.(tableId, next);
  }, [tableId, columnVisibility, columnOrder, columnSizing, columnPinning, onPrefsChange]);

  const allColumns = useMemo<ColumnDef<T, any>[]>(() => {
    if (!enableSelection) return columns;
    const selectCol: ColumnDef<T, any> = {
      id: '__select',
      size: 40,
      enableHiding: false,
      enableSorting: false,
      header: ({ table }) => (
        <Checkbox
          aria-label={t('app.selectAllRows', 'Chọn tất cả các dòng')}
          checked={table.getIsAllRowsSelected()}
          onChange={table.getToggleAllRowsSelectedHandler()}
        />
      ),
      cell: ({ row }) => (
        <Checkbox
          aria-label={`Select row ${row.original.id}`}
          checked={row.getIsSelected()}
          onChange={row.getToggleSelectedHandler()}
          onClick={(e) => e.stopPropagation()}
        />
      ),
    };
    return [selectCol, ...columns];
  }, [columns, enableSelection, t]);

  const table = useReactTable({
    data,
    columns: allColumns,
    getRowId: (row) => row.id,
    state: {
      columnVisibility,
      columnOrder,
      columnSizing,
      columnPinning,
      rowSelection,
    },
    columnResizeMode: 'onChange',
    enableRowSelection: enableSelection,
    onColumnVisibilityChange: setColumnVisibility,
    onColumnOrderChange: setColumnOrder,
    onColumnSizingChange: setColumnSizing,
    onColumnPinningChange: setColumnPinning,
    onRowSelectionChange: setRowSelection,
    getCoreRowModel: getCoreRowModel(),
  });

  // Chỉ cột chọn và cột người dùng đã kéo giãn mới có độ rộng cố định; còn lại bảng tự chia (khớp mockup).
  const explicitWidth = (id: string) => id === '__select' || columnSizing[id] !== undefined;
  const selectedRows = table.getSelectedRowModel().rows.map((r) => r.original);

  const toggleSort = (colId: string) => {
    if (!onOrderByChange) return;
    if (orderBy === colId) {
      onOrderByChange(`-${colId}`);
    } else if (orderBy === `-${colId}`) {
      onOrderByChange('');
    } else {
      onOrderByChange(colId);
    }
  };

  const moveColumn = (colId: string, dir: -1 | 1) => {
    const current =
      columnOrder.length > 0
        ? [...columnOrder]
        : table.getAllLeafColumns().map((c) => c.id);
    const idx = current.indexOf(colId);
    if (idx < 0) return;
    const target = idx + dir;
    if (target < 0 || target >= current.length) return;
    const copy = [...current];
    const [removed] = copy.splice(idx, 1);
    copy.splice(target, 0, removed!);
    setColumnOrder(copy);
  };

  const commitInlineEdit = async (row: T) => {
    if (!editingCell || !onInlineEdit) return;
    await onInlineEdit(row, editingCell.colId, editingCell.value);
    setEditingCell(null);
  };

  return (
    <div
      className="space-y-4"
      data-table-id={tableId}
      data-density={compactDensity ? 'compact' : undefined}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">{toolbarLeft}</div>

        <div className="relative ml-auto flex items-center gap-2">
          {toolbarRight}
          {onExportCsv && (
            <Button variant="outline" size="md" onClick={() => void onExportCsv()}>
              <Download className="h-4 w-4" aria-hidden="true" />
              {t('app.exportCsv')}
            </Button>
          )}
          <Button
            variant="outline"
            size="icon"
            aria-label={t('app.columns')}
            aria-expanded={showColumnMenu}
            title={t('app.columns')}
            onClick={() => setShowColumnMenu((v) => !v)}
          >
            <Columns className="h-4 w-4" aria-hidden="true" />
          </Button>
          <Button
            variant="outline"
            size="icon"
            aria-label={t('settings.density')}
            aria-pressed={compactDensity}
            title={compactDensity ? t('settings.densityComfortable') : t('settings.densityCompact')}
            onClick={() => setCompactDensity((v) => !v)}
          >
            <AlignJustify className="h-4 w-4" aria-hidden="true" />
          </Button>

          {showColumnMenu && (
            <div
              className="absolute right-0 top-10 z-30 w-64 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-surface)] p-3 [box-shadow:var(--wk-shadow-2)]"
              role="menu"
            >
              <div className="mb-2 flex items-center justify-between">
                <span className="text-[length:var(--wk-text-xs)] font-semibold">{t('app.columns')}</span>
                <button
                  type="button"
                  className="text-[length:var(--wk-text-xs)] text-[var(--wk-primary)] hover:underline"
                  onClick={() => {
                    setColumnVisibility({});
                    setColumnOrder([]);
                    setColumnSizing({});
                    setColumnPinning({ left: [], right: [] });
                  }}
                >
                  {t('app.resetColumns')}
                </button>
              </div>
              <div className="max-h-60 space-y-1.5 overflow-y-auto">
                {table
                  .getAllLeafColumns()
                  .filter((c) => c.getCanHide())
                  .map((col) => {
                    const isPinned = col.getIsPinned();
                    return (
                      <div key={col.id} className="flex items-center justify-between gap-2 text-[length:var(--wk-text-xs)]">
                        <label className="flex items-center gap-2">
                          <Checkbox
                            checked={col.getIsVisible()}
                            onChange={col.getToggleVisibilityHandler()}
                          />
                          <span>{String(col.columnDef.header ?? col.id)}</span>
                        </label>
                        <div className="flex items-center gap-1">
                          <button
                            type="button"
                            aria-label={`Move ${col.id} left`}
                            onClick={() => moveColumn(col.id, -1)}
                            className="px-1 text-[var(--wk-muted-fg)] hover:text-[var(--wk-fg)]"
                          >
                            ↑
                          </button>
                          <button
                            type="button"
                            aria-label={`Move ${col.id} right`}
                            onClick={() => moveColumn(col.id, 1)}
                            className="px-1 text-[var(--wk-muted-fg)] hover:text-[var(--wk-fg)]"
                          >
                            ↓
                          </button>
                          <button
                            type="button"
                            aria-label={isPinned ? `Unpin ${col.id}` : `Pin ${col.id}`}
                            onClick={() => col.pin(isPinned ? false : 'left')}
                            className="p-0.5 text-[var(--wk-muted-fg)] hover:text-[var(--wk-fg)]"
                          >
                            {isPinned ? <PinOff className="h-3.5 w-3.5" /> : <Pin className="h-3.5 w-3.5" />}
                          </button>
                        </div>
                      </div>
                    );
                  })}
              </div>
            </div>
          )}
        </div>
      </div>

      {selectedRows.length > 0 && (
        <div
          className="flex flex-wrap items-center gap-1 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-surface)] py-1 pl-4 pr-2 text-[length:var(--wk-text-sm)] [box-shadow:var(--wk-shadow-2)]"
          data-testid="wk-bulk-bar"
        >
          <span className="mr-2 font-semibold text-[var(--wk-fg)]">
            {t('app.selectedCount', { count: selectedRows.length })}
          </span>
          <span className="mr-1 h-5 w-px bg-[var(--wk-border)]" aria-hidden="true" />
          {bulkActions.map((act) => (
            <Button
              key={act.id}
              size="sm"
              variant={act.variant ?? 'ghost'}
              disabledReason={act.disabledReason}
              showDisabledReasonInline={Boolean(act.disabledReason)}
              onClick={() => void act.onAction(selectedRows)}
              className="text-[length:var(--wk-text-sm)]"
            >
              {act.label}
            </Button>
          ))}
          <button
            type="button"
            aria-label={t('app.close')}
            onClick={() => setRowSelection({})}
            className="ml-auto inline-flex h-7 w-7 items-center justify-center rounded-[var(--wk-r-1)] text-[var(--wk-muted-fg)] hover:bg-[var(--wk-subtle)] hover:text-[var(--wk-fg)]"
          >
            <X className="h-4 w-4" aria-hidden="true" />
          </button>
        </div>
      )}

      <DataRegion
        isLoading={isLoading}
        error={error}
        isForbidden={isForbidden}
        requiredPermission={requiredPermission}
        scope={scope}
        isEmpty={data.length === 0}
        filtered={filtered}
        onRetry={onRetry}
        onCreate={onCreate}
        createLabel={createLabel}
        onClearFilters={onClearFilters}
      >
        <div className="overflow-x-auto rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)] [box-shadow:var(--wk-shadow-1)]">
          <table className="w-full border-separate border-spacing-0 text-left text-[length:var(--wk-text-sm)]">
            <thead>
              {table.getHeaderGroups().map((hg) => (
                <tr key={hg.id}>
                  {hg.headers.map((header) => {
                    const sortable = Boolean(onOrderByChange && header.column.getCanSort());
                    const isAsc = orderBy === header.column.id;
                    const isDesc = orderBy === `-${header.column.id}`;
                    const isPinned = header.column.getIsPinned();
                    return (
                      <th
                        key={header.id}
                        scope="col"
                        style={explicitWidth(header.column.id) ? { width: header.getSize() } : undefined}
                        className={cn(
                          'relative select-none whitespace-nowrap border-b border-[var(--wk-border)] bg-[var(--wk-subtle)] px-[var(--wk-cell-px)] py-2 text-[length:var(--wk-text-xs)] font-semibold text-[var(--wk-muted-fg)]',
                          isPinned && 'sticky left-0 z-10 bg-[var(--wk-subtle)]',
                        )}
                      >
                        <div className="flex items-center gap-1">
                          {sortable ? (
                            <button
                              type="button"
                              onClick={() => toggleSort(header.column.id)}
                              className="inline-flex items-center gap-1 hover:text-[var(--wk-fg)]"
                            >
                              {flexRender(header.column.columnDef.header, header.getContext())}
                              {isAsc ? (
                                <ArrowUp className="h-3.5 w-3.5" />
                              ) : isDesc ? (
                                <ArrowDown className="h-3.5 w-3.5" />
                              ) : (
                                <ArrowUpDown className="h-3.5 w-3.5 opacity-40" />
                              )}
                            </button>
                          ) : (
                            flexRender(header.column.columnDef.header, header.getContext())
                          )}
                        </div>
                        {header.column.getCanResize() && (
                          <div
                            onMouseDown={header.getResizeHandler()}
                            onTouchStart={header.getResizeHandler()}
                            className="absolute right-0 top-0 h-full w-1 cursor-col-resize hover:bg-[var(--wk-primary)]"
                          />
                        )}
                      </th>
                    );
                  })}
                </tr>
              ))}
            </thead>
            <tbody className="bg-[var(--wk-surface)]">
              {table.getRowModel().rows.map((row, rowIdx) => {
                const isLast = rowIdx === table.getRowModel().rows.length - 1;
                const isSelected = row.getIsSelected();
                return (
                  <tr
                    key={row.id}
                    onClick={() => onRowClick?.(row.original)}
                    className={cn(
                      'transition-colors hover:bg-[var(--wk-subtle)]/60',
                      onRowClick && 'cursor-pointer',
                      isSelected && 'bg-[var(--wk-primary-soft)] hover:bg-[var(--wk-primary-soft)]',
                    )}
                  >
                    {row.getVisibleCells().map((cell) => {
                      const isPinned = cell.column.getIsPinned();
                      const editable = Boolean(
                        onInlineEdit && (cell.column.columnDef.meta as { editable?: boolean } | undefined)?.editable,
                      );
                      const isEditing =
                        editingCell?.rowId === row.original.id && editingCell.colId === cell.column.id;

                      return (
                        <td
                          key={cell.id}
                          style={explicitWidth(cell.column.id) ? { width: cell.column.getSize() } : undefined}
                          onDoubleClick={(e) => {
                            if (!editable) return;
                            e.stopPropagation();
                            setEditingCell({
                              rowId: row.original.id,
                              colId: cell.column.id,
                              value: String(cell.getValue() ?? ''),
                            });
                          }}
                          className={cn(
                            'px-[var(--wk-cell-px)] py-[var(--wk-row-py)] align-middle text-[var(--wk-fg)]',
                            !isLast && 'border-b border-[var(--wk-border)]',
                            isPinned &&
                              (isSelected
                                ? 'sticky left-0 z-10 bg-[var(--wk-primary-soft)]'
                                : 'sticky left-0 z-10 bg-[var(--wk-surface)]'),
                          )}
                        >
                          {isEditing ? (
                            <Input
                              autoFocus
                              value={editingCell.value}
                              onClick={(e) => e.stopPropagation()}
                              onChange={(e) =>
                                setEditingCell({ ...editingCell, value: e.target.value })
                              }
                              onKeyDown={(e) => {
                                if (e.key === 'Enter') void commitInlineEdit(row.original);
                                if (e.key === 'Escape') setEditingCell(null);
                              }}
                              onBlur={() => void commitInlineEdit(row.original)}
                              className="h-7 text-[length:var(--wk-text-xs)]"
                            />
                          ) : (
                            flexRender(cell.column.columnDef.cell, cell.getContext())
                          )}
                        </td>
                      );
                    })}
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>

        {(onPrevPage || onNextPage || onPageSizeChange || totalSize !== undefined) && (
          <div className="flex flex-wrap items-center gap-2 text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
            {totalSize !== undefined && (
              <span>{t('app.totalItems', { count: totalSize })}</span>
            )}
            <div className="ml-auto flex items-center gap-2">
              {onPageSizeChange && (
                <div className="flex items-center gap-1.5">
                  <Select
                    aria-label={t('app.pageSize')}
                    value={String(pageSize)}
                    onChange={(e) => onPageSizeChange(Number(e.target.value))}
                    className="h-8 w-20 text-[length:var(--wk-text-xs)]"
                  >
                    {[20, 50, 100, 200].map((s) => (
                      <option key={s} value={s}>
                        {s}
                      </option>
                    ))}
                  </Select>
                  <span>{t('app.pageSize')}</span>
                </div>
              )}
              {onPrevPage && (
                <Button size="md" variant="outline" disabled={!hasPrevPage} onClick={onPrevPage}>
                  {t('app.previousPage')}
                </Button>
              )}
              {onNextPage && (
                <Button size="md" variant="outline" disabled={!hasNextPage} onClick={onNextPage}>
                  {t('app.nextPage')}
                </Button>
              )}
            </div>
          </div>
        )}
      </DataRegion>
    </div>
  );
}
