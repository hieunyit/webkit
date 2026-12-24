import React, { useMemo } from 'react';
import {
  getCoreRowModel,
  getFilteredRowModel,
  getPaginationRowModel,
  getSortedRowModel,
  useReactTable,
  type ColumnDef,
  type ColumnPinningState,
} from '@tanstack/react-table';
import { useTranslation } from 'react-i18next';
import { DataRegion } from './DataStates';
import { BulkActionBar } from './BulkActionBar';
import { SELECT_COL, type TableColumnPrefs } from './dataTableLayout';
import { exportTableCsv } from './dataTableCsv';
import { DataTableGrid } from './DataTableGrid';
import { DataTablePagination } from './DataTablePagination';
import { SelectAllBanner } from './DataTableSelectAllBanner';
import { DataTableToolbar } from './DataTableToolbar';
import { useColumnState } from './useColumnState';
import { useInlineEdit } from './useInlineEdit';
import { useSortingPagination } from './useSortingPagination';
import { useSelectColumn, useTableSelection } from './useTableSelection';
import { useColumnMenu, useTableDensity } from './useTableView';

export { layoutToPrefs, prefsToLayout } from './dataTableLayout';
export type { DataTableColumnMeta, TableColumnPrefs } from './dataTableLayout';

/** Lựa chọn hiện tại: danh sách dòng đã tải (có thể qua nhiều trang), hoặc "tất cả N kết quả khớp bộ lọc". */
export type TableSelection<T> = { kind: 'ids'; rows: T[] } | { kind: 'filter'; count: number };

export interface BulkActionContext<T> {
  selection: TableSelection<T>;
  /** Bỏ chọn (gọi sau khi chạy xong). */
  clear: () => void;
}

export interface BulkAction<T> {
  id: string;
  label: string;
  icon?: React.ComponentType<{ className?: string }>;
  variant?: 'primary' | 'secondary' | 'outline' | 'ghost' | 'danger';
  disabledReason?: string;
  /** Nhận được lựa chọn "tất cả N kết quả" (server lọc thay vì nhận id). Không có thì nút khoá ở chế độ đó. */
  supportsFilter?: boolean;
  onAction: (rows: T[], ctx: BulkActionContext<T>) => void | Promise<void>;
}

function normalizeSearch(value: string) {
  return value.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLocaleLowerCase();
}

function globalTextFilter(row: { getAllCells: () => Array<{ getValue: () => unknown }> }, _columnId: string, value: unknown) {
  const needle = normalizeSearch(String(value ?? '').trim());
  if (!needle) return true;
  return row.getAllCells().some((cell) => {
    const cellValue = cell.getValue();
    if (cellValue == null || typeof cellValue === 'object') return false;
    return normalizeSearch(String(cellValue)).includes(needle);
  });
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
  /** Dữ liệu đầy đủ ở client: bật tìm kiếm trên cột, sắp xếp và phân trang nội bộ. */
  clientSide?: boolean;
  searchValue?: string;
  bulkActions?: BulkAction<T>[];
  orderBy?: string;
  onOrderByChange?: (nextOrderBy: string) => void;
  pageSize?: number;
  onPageSizeChange?: (size: number) => void;
  hasPrevPage?: boolean;
  hasNextPage?: boolean;
  onPrevPage?: () => void;
  onNextPage?: () => void;
  /** Câu hiện khi danh sách rỗng và không lọc, vd. "Chưa có tài khoản dịch vụ" kèm lời giải thích ngắn. */
  emptyTitle?: string;
  emptyDescription?: string;
  totalSize?: number;
  onExportCsv?: () => void | Promise<void>;
  /** Bật xuất CSV tại chỗ cho các bảng có đủ dữ liệu trong `data`; callback tùy chỉnh luôn được ưu tiên. */
  enableCsvExport?: boolean;
  initialPrefs?: TableColumnPrefs;
  onPrefsChange?: (tableId: string, prefs: TableColumnPrefs) => void;
  onRowClick?: (row: T) => void;
  /** Đổi giá trị này (vd. chuỗi bộ lọc) thì bỏ chọn — lựa chọn "tất cả N kết quả" gắn với bộ lọc hiện tại. */
  selectionResetKey?: string;
  /** Nhãn dòng cho aria-label của ô chọn (mặc định: id). */
  getRowLabel?: (row: T) => string;
  onInlineEdit?: (row: T, columnId: string, value: string) => Promise<void>;
  toolbarLeft?: React.ReactNode;
  /** Phần tử đặt bên phải toolbar, trước các nút Xuất CSV/cột/mật độ (ví dụ "Bộ lọc đã lưu"). */
  toolbarRight?: React.ReactNode;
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
  clientSide = false,
  searchValue,
  bulkActions = [],
  orderBy,
  onOrderByChange,
  pageSize = 50,
  onPageSizeChange,
  hasPrevPage = false,
  hasNextPage = false,
  onPrevPage,
  onNextPage,
  emptyTitle,
  emptyDescription,
  totalSize,
  onExportCsv,
  enableCsvExport = false,
  initialPrefs,
  onPrefsChange,
  onRowClick,
  selectionResetKey,
  getRowLabel,
  onInlineEdit,
  toolbarLeft,
  toolbarRight,
}: DataTableProps<T>) {
  const { t } = useTranslation('core');
  const {
    columnVisibility,
    columnOrder,
    columnSizing,
    columnPinning,
    setColumnVisibility,
    setColumnOrder,
    setColumnSizing,
    setColumnPinning,
    resetLayout,
  } = useColumnState({ tableId, columns, enableSelection, initialPrefs, onPrefsChange });
  const {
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
  } = useTableSelection(data, selectionResetKey);
  const columnMenu = useColumnMenu();
  const { showColumnMenu, setShowColumnMenu, columnButtonRef } = columnMenu;
  const densityState = useTableDensity();
  const inlineEdit = useInlineEdit(onInlineEdit);
  const { sortingState, localPageIndex, effectivePageSize, changeSorting, changePagination, toggleSort } =
    useSortingPagination({ clientSide, orderBy, onOrderByChange, pageSize, onPageSizeChange, searchValue, lastClicked });
  const { selectCol, sel } = useSelectColumn<T>({ togglePage, toggleRow, t, getRowLabel });

  const allColumns = useMemo<ColumnDef<T, any>[]>(
    () => (enableSelection ? [selectCol, ...columns] : columns),
    [columns, enableSelection, selectCol],
  );

  // Có cột ghim thì cột chọn luôn ghim đầu tiên (không bị cột ghim đẩy ra sau).
  const effectivePinning = useMemo<ColumnPinningState>(() => {
    const left = (columnPinning.left ?? []).filter((id) => id !== SELECT_COL);
    return { left: enableSelection && left.length > 0 ? [SELECT_COL, ...left] : left, right: columnPinning.right ?? [] };
  }, [columnPinning, enableSelection]);

  const table = useReactTable({
    data,
    columns: allColumns,
    getRowId: (row) => row.id,
    state: {
      columnVisibility,
      columnOrder,
      columnSizing,
      columnPinning: effectivePinning,
      rowSelection,
      sorting: sortingState,
      pagination: { pageIndex: localPageIndex, pageSize: effectivePageSize },
      globalFilter: clientSide ? (searchValue ?? '') : undefined,
    },
    columnResizeMode: 'onChange',
    enableRowSelection: enableSelection,
    onColumnVisibilityChange: setColumnVisibility,
    onColumnOrderChange: setColumnOrder,
    onColumnSizingChange: setColumnSizing,
    onColumnPinningChange: setColumnPinning,
    onSortingChange: changeSorting,
    onPaginationChange: changePagination,
    getCoreRowModel: getCoreRowModel(),
    getFilteredRowModel: clientSide ? getFilteredRowModel() : undefined,
    getSortedRowModel: clientSide ? getSortedRowModel() : undefined,
    getPaginationRowModel: clientSide ? getPaginationRowModel() : undefined,
    globalFilterFn: globalTextFilter,
  });

  const visiblePageRows = clientSide ? table.getRowModel().rows.map((row) => row.original) : data;
  currentPageRows.current = visiblePageRows;
  const pageSelectedCount = visiblePageRows.reduce((n, r) => n + (selected.has(r.id) ? 1 : 0), 0);
  const pageAllSelected = visiblePageRows.length > 0 && (allMatching || pageSelectedCount === visiblePageRows.length);
  const pageSomeSelected = !pageAllSelected && pageSelectedCount > 0;
  const selectedCount = allMatching && totalSize !== undefined && !clientSide ? totalSize : selected.size;
  pageAllSelectedRef.current = pageAllSelected;
  sel.current = { togglePage, toggleRow, pageAllSelected, pageSomeSelected, t, getRowLabel };
  const totalItems = clientSide ? table.getFilteredRowModel().rows.length : totalSize;

  const exportCsv = () => {
    if (onExportCsv) {
      void onExportCsv();
      return;
    }
    exportTableCsv(table, tableId, clientSide);
  };

  const selection: TableSelection<T> =
    allMatching && totalSize !== undefined && !clientSide ? { kind: 'filter', count: totalSize } : { kind: 'ids', rows: selectedRows };
  const canSelectAllMatching =
    enableSelection &&
    !clientSide &&
    pageAllSelected &&
    !allMatching &&
    totalSize !== undefined &&
    totalSize > selected.size &&
    bulkActions.some((a) => a.supportsFilter);

  return (
    <div
      className="space-y-4"
      data-table-id={tableId}
      data-density={densityState.density}
      onKeyDown={(e) => {
        if (e.key === 'Escape' && showColumnMenu) {
          // Esc đóng menu cột, trả tiêu điểm về nút; không xoá lựa chọn dòng.
          e.preventDefault();
          setShowColumnMenu(false);
          columnButtonRef.current?.focus();
          return;
        }
        if (e.key !== 'Escape' || e.defaultPrevented || selectedCount === 0) return;
        const el = e.target as HTMLElement;
        if (el.tagName === 'TEXTAREA' || el.tagName === 'SELECT' || (el.tagName === 'INPUT' && (el as HTMLInputElement).type !== 'checkbox')) return;
        e.preventDefault();
        clearSelection();
      }}
    >
      <DataTableToolbar
        table={table}
        toolbarLeft={toolbarLeft}
        toolbarRight={toolbarRight}
        showExport={Boolean(onExportCsv || enableCsvExport)}
        onExport={exportCsv}
        columnMenu={columnMenu}
        densityState={densityState}
        enableSelection={enableSelection}
        setColumnOrder={setColumnOrder}
        resetLayout={resetLayout}
      />

      {enableSelection && (canSelectAllMatching || allMatching) && (
        <SelectAllBanner
          allMatching={allMatching}
          totalSize={totalSize}
          pageCount={data.length}
          onClear={clearSelection}
          onSelectAllMatching={() => setAllMatching(true)}
        />
      )}

      <DataRegion
        isLoading={isLoading}
        error={error}
        isForbidden={isForbidden}
        requiredPermission={requiredPermission}
        scope={scope}
        isEmpty={clientSide ? table.getFilteredRowModel().rows.length === 0 : data.length === 0}
        filtered={filtered ?? Boolean(searchValue)}
        onRetry={onRetry}
        onCreate={onCreate}
        createLabel={createLabel}
        onClearFilters={onClearFilters}
        emptyTitle={emptyTitle}
        emptyDescription={emptyDescription}
      >
        <DataTableGrid
          table={table}
          clientSide={clientSide}
          enableSelection={enableSelection}
          onOrderByChange={onOrderByChange}
          toggleSort={toggleSort}
          onRowClick={onRowClick}
          onInlineEdit={onInlineEdit}
          inlineEdit={inlineEdit}
          columnSizing={columnSizing}
          setColumnSizing={setColumnSizing}
        />

        <BulkActionBar
          count={selectedCount}
          countLabel={allMatching ? t('bulk.allMatchingCount', { count: selectedCount }) : undefined}
          onClear={clearSelection}
          actions={bulkActions.map((act) => ({
            id: act.id,
            label: act.label,
            icon: act.icon,
            variant: act.variant,
            disabledReason:
              act.disabledReason ?? (selection.kind === 'filter' && !act.supportsFilter ? t('bulk.filterUnsupported') : undefined),
            onClick: () => void act.onAction(selection.kind === 'ids' ? selection.rows : [], { selection, clear: clearSelection }),
          }))}
        />

        {(clientSide || onPrevPage || onNextPage || onPageSizeChange || totalSize !== undefined) && (
          <DataTablePagination
            table={table}
            clientSide={clientSide}
            totalItems={totalItems}
            pageSize={pageSize}
            effectivePageSize={effectivePageSize}
            onPageSizeChange={onPageSizeChange}
            hasPrevPage={hasPrevPage}
            hasNextPage={hasNextPage}
            onPrevPage={onPrevPage}
            onNextPage={onNextPage}
          />
        )}
      </DataRegion>
    </div>
  );
}
