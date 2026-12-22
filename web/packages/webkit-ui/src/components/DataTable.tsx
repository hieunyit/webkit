import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  flexRender,
  getCoreRowModel,
  getFilteredRowModel,
  getPaginationRowModel,
  getSortedRowModel,
  useReactTable,
  type ColumnDef,
  type ColumnOrderState,
  type ColumnPinningState,
  type ColumnSizingState,
  type PaginationState,
  type RowSelectionState,
  type SortingState,
  type Updater,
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
} from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  readTableLayoutCache,
  useDensityPreference,
  useTableLayoutStore,
  writeTableLayoutCache,
  type DensityMode,
  type TableLayoutConfig,
} from '@hieunyit/webkit-core';
import { cn } from '../lib/cn';
import { Button, Checkbox, Input, Select } from './primitives';
import { DataRegion } from './DataStates';
import { BulkActionBar } from './BulkActionBar';

export interface TableColumnPrefs {
  visibility?: VisibilityState;
  order?: ColumnOrderState;
  sizing?: ColumnSizingState;
  pinning?: ColumnPinningState;
}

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

/**
 * Chuyển bố cục nội bộ ↔ TableLayoutConfig của server/cache:
 * `columns` = thứ tự của MỌI cột biết lúc lưu, `hidden` = cột người dùng ẩn (con của columns).
 */
export function prefsToLayout(prefs: TableColumnPrefs, allIds: string[]): TableLayoutConfig {
  // Giới hạn giống server: id cột ^[A-Za-z0-9_.:-]{1,64}$, ≤100 cột, độ rộng 40..2000.
  const ids = allIds.filter((id) => id !== SELECT_COL && LAYOUT_COL_RE.test(id)).slice(0, LAYOUT_MAX_COLS);
  const order = prefs.order && prefs.order.length > 0 ? prefs.order.filter((id) => ids.includes(id)) : [];
  for (const id of ids) if (!order.includes(id)) order.push(id);
  const widths: Record<string, number> = {};
  for (const [id, w] of Object.entries(prefs.sizing ?? {})) {
    if (ids.includes(id) && Number.isFinite(w)) widths[id] = Math.min(LAYOUT_MAX_WIDTH, Math.max(LAYOUT_MIN_WIDTH, Math.round(w)));
  }
  const out: TableLayoutConfig = { columns: order, hidden: order.filter((id) => prefs.visibility?.[id] === false) };
  if (Object.keys(widths).length > 0) out.widths = widths;
  const pinned = (prefs.pinning?.left ?? []).filter((id) => ids.includes(id));
  if (pinned.length > 0) out.pinned = pinned;
  return out;
}

/**
 * Ngược lại. Cột có trong code nhưng không có trong `columns` (thêm sau khi lưu) được HIỆN và chèn ở vị trí mặc định
 * (ngay sau cột đứng trước nó trong code). Payload cũ (không có `hidden`): cột không có trong `columns` là ẩn.
 */
export function layoutToPrefs(layout: TableLayoutConfig, allIds: string[]): TableColumnPrefs {
  const ids = allIds.filter((id) => id !== SELECT_COL);
  const listed = layout.columns.filter((id) => ids.includes(id));
  const legacy = !Array.isArray(layout.hidden);
  const hidden = new Set(legacy ? ids.filter((id) => !listed.includes(id)) : (layout.hidden ?? []));
  const order = [...listed];
  ids.forEach((id, i) => {
    if (order.includes(id)) return;
    if (legacy) {
      order.push(id); // dạng cũ: cột vắng mặt bị ẩn, xếp cuối như trước
      return;
    }
    let at = 0;
    for (let j = i - 1; j >= 0; j--) {
      const k = order.indexOf(ids[j]!);
      if (k >= 0) {
        at = k + 1;
        break;
      }
    }
    order.splice(at, 0, id);
  });
  const visibility: VisibilityState = {};
  for (const id of ids) if (hidden.has(id)) visibility[id] = false;
  return {
    visibility,
    order: [...(allIds.includes(SELECT_COL) ? [SELECT_COL] : []), ...order],
    sizing: { ...(layout.widths ?? {}) },
    pinning: { left: (layout.pinned ?? []).filter((id) => ids.includes(id)), right: [] },
  };
}

function isLayout(x: unknown): x is TableLayoutConfig {
  return Boolean(x) && Array.isArray((x as { columns?: unknown }).columns);
}

const SELECT_COL = '__select';
const LAYOUT_COL_RE = /^[A-Za-z0-9_.:-]{1,64}$/;
const LAYOUT_MAX_COLS = 100;
const LAYOUT_MIN_WIDTH = 40;
const LAYOUT_MAX_WIDTH = 2000;
const SAVE_DEBOUNCE_MS = 600;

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

/** Click/phím xuất phát từ phần tử tương tác bên trong dòng (nút, link, ô nhập...) thì không mở dòng. */
function isFromInteractive(target: EventTarget | null, row: HTMLElement): boolean {
  const el = target instanceof Element ? target.closest('button,a,input,select,textarea,label,[role="button"],[data-row-click-ignore]') : null;
  return Boolean(el && el !== row && row.contains(el));
}

function columnIds<T>(columns: ColumnDef<T, any>[]): string[] {
  return columns
    .map((c) => c.id ?? ((c as { accessorKey?: unknown }).accessorKey as string | undefined))
    .filter((x): x is string => typeof x === 'string');
}

/** Gợi ý bố cục của một cột, đặt ở `ColumnDef.meta`. */
export interface DataTableColumnMeta {
  editable?: boolean;
  /** Nội dung ngắn (ngày giờ, trạng thái, mã): không xuống dòng, để cột chữ dài nhận phần rộng còn lại. */
  nowrap?: boolean;
  /** Ẩn lúc đầu; người dùng bật lại trong menu Cột. Bố cục đã lưu của người dùng luôn được ưu tiên. */
  defaultHidden?: boolean;
  /** Ẩn trên màn hình hẹp (< 768px). Chỉ dùng cho cột phụ có trong trang chi tiết của dòng. */
  hideOnMobile?: boolean;
}
/** Header text for accessible names; a function/element header falls back to the column id. */
const headerText = (column: { id: string; columnDef: { header?: unknown } }) =>
  typeof column.columnDef.header === 'string' ? column.columnDef.header : column.id;
const RESIZE_STEP = 10;
const metaOf = (def: { meta?: unknown }) => (def.meta ?? {}) as DataTableColumnMeta;

function defaultVisibility<T>(columns: ColumnDef<T, any>[]): VisibilityState {
  const ids = columnIds(columns);
  const out: VisibilityState = {};
  columns.filter((c) => c.id ?? (c as { accessorKey?: unknown }).accessorKey).forEach((c, i) => {
    if (metaOf(c).defaultHidden) out[ids[i]!] = false;
  });
  return out;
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

  const [showColumnMenu, setShowColumnMenu] = useState(false);
  const columnMenuRef = useRef<HTMLDivElement | null>(null);
  const columnButtonRef = useRef<HTMLButtonElement | null>(null);
  // Menu cột: click ra ngoài thì đóng (Esc xử lý ở onKeyDown của khung bảng, không đụng tới lựa chọn dòng).
  useEffect(() => {
    if (!showColumnMenu) return;
    const onDown = (e: MouseEvent | TouchEvent) => {
      const target = e.target as Node | null;
      if (!target) return;
      if (columnMenuRef.current?.contains(target) || columnButtonRef.current?.contains(target)) return;
      setShowColumnMenu(false);
    };
    document.addEventListener('mousedown', onDown);
    document.addEventListener('touchstart', onDown);
    return () => {
      document.removeEventListener('mousedown', onDown);
      document.removeEventListener('touchstart', onDown);
    };
  }, [showColumnMenu]);
  // Mật độ theo tuỳ chọn tài khoản (preferences.table_density); ngoài app (story/test) giữ cục bộ.
  const densityPref = useDensityPreference();
  const [localDensity, setLocalDensity] = useState<DensityMode>('comfortable');
  const density: DensityMode = densityPref?.density ?? localDensity;
  const compactDensity = density === 'compact';
  const toggleDensity = () => {
    const next: DensityMode = compactDensity ? 'comfortable' : 'compact';
    if (densityPref) void densityPref.setDensity(next).catch(() => undefined);
    else setLocalDensity(next);
  };
  const [editingCell, setEditingCell] = useState<{ rowId: string; colId: string; value: string } | null>(null);
  const [localSorting, setLocalSorting] = useState<SortingState>([]);
  const [localPageIndex, setLocalPageIndex] = useState(0);
  const [localPageSize, setLocalPageSize] = useState(pageSize);
  const effectivePageSize = clientSide && !onPageSizeChange ? localPageSize : pageSize;
  const sortingState: SortingState = !clientSide && onOrderByChange
    ? orderBy
      ? [{ id: orderBy.startsWith('-') ? orderBy.slice(1) : orderBy, desc: orderBy.startsWith('-') }]
      : []
    : localSorting;

  useEffect(() => {
    if (!onPageSizeChange) setLocalPageSize(pageSize);
  }, [pageSize, onPageSizeChange]);
  useEffect(() => {
    setLocalPageIndex(0);
    lastClicked.current = null;
  }, [clientSide, searchValue]);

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

  // Hàm vẽ cột chọn phải giữ nguyên danh tính (flexRender coi hàm là component: đổi hàm = mount lại ô,
  // mất focus/click đang diễn ra). Trạng thái mới nhất đọc qua ref.
  const sel = useRef({ togglePage, toggleRow, pageAllSelected: false, pageSomeSelected: false, t, getRowLabel });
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
  const allColumns = useMemo<ColumnDef<T, any>[]>(
    () => (enableSelection ? [selectCol, ...columns] : columns),
    [columns, enableSelection, selectCol],
  );

  // Có cột ghim thì cột chọn luôn ghim đầu tiên (không bị cột ghim đẩy ra sau).
  const effectivePinning = useMemo<ColumnPinningState>(() => {
    const left = (columnPinning.left ?? []).filter((id) => id !== SELECT_COL);
    return { left: enableSelection && left.length > 0 ? [SELECT_COL, ...left] : left, right: columnPinning.right ?? [] };
  }, [columnPinning, enableSelection]);

  const changeSorting = (updater: Updater<SortingState>) => {
    const next = typeof updater === 'function' ? updater(sortingState) : updater;
    if (!clientSide && onOrderByChange) {
      const first = next[0];
      onOrderByChange(first ? `${first.desc ? '-' : ''}${first.id}` : '');
      return;
    }
    setLocalSorting(next);
    setLocalPageIndex(0);
  };
  const changePagination = (updater: Updater<PaginationState>) => {
    if (!clientSide) return;
    const current = { pageIndex: localPageIndex, pageSize: effectivePageSize };
    const next = typeof updater === 'function' ? updater(current) : updater;
    setLocalPageIndex(next.pageIndex);
    if (next.pageSize !== effectivePageSize) {
      if (onPageSizeChange) onPageSizeChange(next.pageSize);
      else setLocalPageSize(next.pageSize);
    }
  };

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
    const exportColumns = table.getVisibleLeafColumns().filter((column) => column.id !== SELECT_COL);
    const exportRows = clientSide ? table.getPrePaginationRowModel().rows : table.getCoreRowModel().rows;
    const encode = (value: unknown) => {
      const raw = value == null
        ? ''
        : typeof value === 'string'
          ? value
          : typeof value === 'object'
            ? JSON.stringify(value)
            : String(value);
      const safe = typeof value === 'string' && /^\s*[=+@-]/.test(raw) ? `'${raw}` : raw;
      return `"${safe.replace(/"/g, '""')}"`;
    };
    const header = exportColumns.map((column) => encode(typeof column.columnDef.header === 'string' ? column.columnDef.header : column.id));
    const records = exportRows.map((row) => exportColumns.map((column) => encode(row.getValue(column.id))).join(','));
    const csv = `\uFEFF${[header.join(','), ...records].join('\r\n')}`;
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement('a');
    anchor.href = url;
    anchor.download = `${tableId.replace(/[^A-Za-z0-9._-]/g, '_') || 'table'}.csv`;
    document.body.append(anchor);
    anchor.click();
    anchor.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  };

  // Chỉ cột chọn và cột người dùng đã kéo giãn mới có độ rộng cố định; còn lại bảng tự chia (khớp mockup).
  const explicitWidth = (id: string) => id === SELECT_COL || columnSizing[id] !== undefined;
  /**
   * Cột ghim: độ rộng cố định (= getSize) và `left` cộng dồn độ rộng các cột ghim đứng trước,
   * để nhiều cột ghim không chồng lên nhau khi cuộn ngang.
   */
  const cellStyle = (column: { id: string; getIsPinned: () => false | 'left' | 'right'; getSize: () => number; getStart: (p?: 'left' | 'right' | 'center') => number }): React.CSSProperties | undefined => {
    if (column.getIsPinned() === 'left') {
      const w = column.getSize();
      return { width: w, minWidth: w, maxWidth: w, left: column.getStart('left') };
    }
    return explicitWidth(column.id) ? { width: column.getSize() } : undefined;
  };
  const selectedRows = useMemo(() => [...selected.values()], [selected]);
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
    const current = table.getAllLeafColumns().map((c) => c.id).filter((id) => id !== SELECT_COL);
    const idx = current.indexOf(colId);
    if (idx < 0) return;
    const target = idx + dir;
    if (target < 0 || target >= current.length) return;
    const copy = [...current];
    const [removed] = copy.splice(idx, 1);
    copy.splice(target, 0, removed!);
    setColumnOrder(enableSelection ? [SELECT_COL, ...copy] : copy);
  };

  // Enter and the blur it triggers (or a second Enter) must not save twice; a failed save keeps the editor open.
  const inlineSaving = useRef(false);
  const cancelledInline = useRef(false);
  // Value the caller rejected: a later blur does not resend it unchanged (Enter is the explicit retry).
  const failedInline = useRef<{ rowId: string; colId: string; value: string } | null>(null);
  const commitInlineEdit = async (row: T, explicit = true) => {
    if (!editingCell || !onInlineEdit || inlineSaving.current) return;
    const failed = failedInline.current;
    if (!explicit && failed && failed.rowId === editingCell.rowId && failed.colId === editingCell.colId && failed.value === editingCell.value) return;
    inlineSaving.current = true;
    try {
      await onInlineEdit(row, editingCell.colId, editingCell.value);
      failedInline.current = null;
      setEditingCell(null);
    } catch {
      // The caller reports the error; stay in edit mode so the value is not lost.
      failedInline.current = { rowId: editingCell.rowId, colId: editingCell.colId, value: editingCell.value };
    } finally {
      inlineSaving.current = false;
    }
  };

  return (
    <div
      className="space-y-4"
      data-table-id={tableId}
      data-density={density}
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
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">{toolbarLeft}</div>

        <div className="relative ml-auto flex items-center gap-2">
          {toolbarRight}
          {(onExportCsv || enableCsvExport) && (
            <Button variant="outline" size="md" onClick={exportCsv}>
              <Download className="h-4 w-4" aria-hidden="true" />
              {t('app.exportCsv')}
            </Button>
          )}
          <Button
            ref={columnButtonRef}
            variant="outline"
            size="icon"
            aria-label={t('app.columns')}
            aria-haspopup="true"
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
            onClick={toggleDensity}
          >
            <AlignJustify className="h-4 w-4" aria-hidden="true" />
          </Button>

          {showColumnMenu && (
            <div
              ref={columnMenuRef}
              data-testid="wk-column-menu"
              className="absolute right-0 top-10 z-30 w-64 rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-surface)] p-3 [box-shadow:var(--wk-shadow-2)]"
              role="group"
              aria-label={t('app.columns')}
            >
              <div className="mb-2 flex items-center justify-between">
                <span className="text-[length:var(--wk-text-xs)] font-semibold">{t('app.columns')}</span>
                <button
                  type="button"
                  className="text-[length:var(--wk-text-xs)] text-[var(--wk-primary)] hover:underline"
                  onClick={resetLayout}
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
                          <span>{headerText(col)}</span>
                        </label>
                        <div className="flex items-center gap-1">
                          <button
                            type="button"
                            aria-label={t('app.moveColumnLeft', { column: headerText(col) })}
                            onClick={() => moveColumn(col.id, -1)}
                            className="inline-flex h-6 w-6 items-center justify-center text-[var(--wk-muted-fg)] hover:text-[var(--wk-fg)]"
                          >
                            ↑
                          </button>
                          <button
                            type="button"
                            aria-label={t('app.moveColumnRight', { column: headerText(col) })}
                            onClick={() => moveColumn(col.id, 1)}
                            className="inline-flex h-6 w-6 items-center justify-center text-[var(--wk-muted-fg)] hover:text-[var(--wk-fg)]"
                          >
                            ↓
                          </button>
                          <button
                            type="button"
                            aria-label={t(isPinned ? 'app.unpinColumn' : 'app.pinColumn', { column: headerText(col) })}
                            onClick={() => col.pin(isPinned ? false : 'left')}
                            className="inline-flex h-6 w-6 items-center justify-center text-[var(--wk-muted-fg)] hover:text-[var(--wk-fg)]"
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

      {enableSelection && (canSelectAllMatching || allMatching) && (
        <div
          role="status"
          data-testid="wk-select-all-banner"
          className="flex flex-wrap items-center justify-center gap-2 rounded-[var(--wk-r-2)] bg-[var(--wk-primary-soft)] px-4 py-2 text-[length:var(--wk-text-sm)] text-[var(--wk-fg)]"
        >
          {allMatching ? (
            <>
              <span>{t('bulk.allMatchingSelected', { count: totalSize })}</span>
              <button type="button" className="font-semibold text-[var(--wk-primary)] hover:underline" onClick={clearSelection}>
                {t('bulk.clearSelection')}
              </button>
            </>
          ) : (
            <>
              <span>{t('bulk.pageSelected', { count: data.length })}</span>
              <button
                type="button"
                className="font-semibold text-[var(--wk-primary)] hover:underline"
                onClick={() => setAllMatching(true)}
              >
                {t('bulk.selectAllMatching', { count: totalSize })}
              </button>
            </>
          )}
        </div>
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
        <div className="wk-frame overflow-x-auto rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)] [box-shadow:var(--wk-shadow-1)]">
          <table className="w-full border-separate border-spacing-0 text-left text-[length:var(--wk-text-sm)]">
            <thead>
              {table.getHeaderGroups().map((hg) => (
                <tr key={hg.id}>
                  {hg.headers.map((header) => {
                    const sortable = Boolean((onOrderByChange || clientSide) && header.column.getCanSort());
                    const sortDirection = header.column.getIsSorted();
                    const isPinned = header.column.getIsPinned();
                    return (
                      <th
                        key={header.id}
                        scope="col"
                        // Keeps the resize handle's label out of the column header name.
                        aria-label={header.column.getCanResize() && typeof header.column.columnDef.header === 'string' ? header.column.columnDef.header : undefined}
                        aria-sort={sortDirection === 'asc' ? 'ascending' : sortDirection === 'desc' ? 'descending' : 'none'}
                        style={cellStyle(header.column)}
                        className={cn(
                          'relative select-none whitespace-nowrap border-b border-[var(--wk-border)] bg-[var(--wk-subtle)] px-[var(--wk-cell-px)] py-2 text-[length:var(--wk-text-xs)] font-semibold uppercase tracking-[0.045em] text-[var(--wk-muted-fg)]',
                          isPinned && 'sticky z-10 overflow-hidden text-ellipsis bg-[var(--wk-subtle)]',
                          metaOf(header.column.columnDef).hideOnMobile && 'max-md:hidden',
                        )}
                      >
                        <div className="flex items-center gap-1">
                          {sortable ? (
                            <button
                              type="button"
                              onClick={() => clientSide ? header.column.toggleSorting(undefined, false) : toggleSort(header.column.id)}
                              className="inline-flex items-center gap-1 hover:text-[var(--wk-fg)]"
                            >
                              {flexRender(header.column.columnDef.header, header.getContext())}
                              {sortDirection === 'asc' ? (
                                <ArrowUp className="h-3.5 w-3.5" />
                              ) : sortDirection === 'desc' ? (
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
                            role="separator"
                            aria-orientation="vertical"
                            aria-label={t('app.resizeColumn', { column: headerText(header.column) })}
                            aria-valuenow={Math.round(header.getSize())}
                            aria-valuemin={LAYOUT_MIN_WIDTH}
                            aria-valuemax={LAYOUT_MAX_WIDTH}
                            tabIndex={0}
                            onMouseDown={header.getResizeHandler()}
                            onTouchStart={header.getResizeHandler()}
                            onKeyDown={(e) => {
                              if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
                              e.preventDefault();
                              const id = header.column.id;
                              // Until resized, the table lays the column out itself: start from the rendered width.
                              const current = columnSizing[id] ?? (e.currentTarget.closest('th')?.offsetWidth || header.getSize());
                              const next = current + (e.key === 'ArrowLeft' ? -RESIZE_STEP : RESIZE_STEP);
                              setColumnSizing((prev) => ({ ...prev, [id]: Math.min(LAYOUT_MAX_WIDTH, Math.max(LAYOUT_MIN_WIDTH, next)) }));
                            }}
                            // 12px hit area, 2px visible line.
                            className="absolute right-0 top-0 h-full w-3 cursor-col-resize touch-none after:absolute after:inset-y-0 after:right-0 after:w-0.5 hover:after:bg-[var(--wk-primary)] focus-visible:after:bg-[var(--wk-focus)]"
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
                    data-row-id={row.id}
                    tabIndex={onRowClick ? 0 : undefined}
                    aria-selected={enableSelection ? isSelected : undefined}
                    onClick={(e) => {
                      if (!onRowClick || isFromInteractive(e.target, e.currentTarget)) return;
                      onRowClick(row.original);
                    }}
                    onKeyDown={(e) => {
                      // Bàn phím: Enter/Space trên chính dòng mở dòng (giống click); phím trong ô con (nút, ô nhập) bỏ qua.
                      if (!onRowClick || e.target !== e.currentTarget) return;
                      if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault();
                        onRowClick(row.original);
                      }
                    }}
                    className={cn(
                      'transition-colors hover:bg-[var(--wk-subtle)]/60',
                      onRowClick &&
                        'cursor-pointer focus-visible:outline-none focus-visible:[box-shadow:inset_0_0_0_2px_var(--wk-focus)]',
                      isSelected && 'bg-[var(--wk-primary-soft)] hover:bg-[var(--wk-primary-soft)]',
                    )}
                  >
                    {row.getVisibleCells().map((cell) => {
                      const isPinned = cell.column.getIsPinned();
                      const editable = Boolean(
                        onInlineEdit && metaOf(cell.column.columnDef).editable,
                      );
                      const isEditing =
                        editingCell?.rowId === row.original.id && editingCell.colId === cell.column.id;

                      return (
                        <td
                          key={cell.id}
                          style={cellStyle(cell.column)}
                          onDoubleClick={(e) => {
                            if (!editable) return;
                            e.stopPropagation();
                            cancelledInline.current = false;
                            setEditingCell({
                              rowId: row.original.id,
                              colId: cell.column.id,
                              value: String(cell.getValue() ?? ''),
                            });
                          }}
                          className={cn(
                            'px-[var(--wk-cell-px)] py-[var(--wk-row-py)] align-middle text-[var(--wk-fg)]',
                            !isLast && 'border-b border-[var(--wk-border)]',
                            metaOf(cell.column.columnDef).nowrap && 'whitespace-nowrap',
                            metaOf(cell.column.columnDef).hideOnMobile && 'max-md:hidden',
                            isPinned &&
                              (isSelected
                                ? 'sticky z-10 overflow-hidden text-ellipsis bg-[var(--wk-primary-soft)]'
                                : 'sticky z-10 overflow-hidden text-ellipsis bg-[var(--wk-surface)]'),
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
                                if (e.key === 'Escape') {
                                  e.stopPropagation();
                                  cancelledInline.current = true;
                                  failedInline.current = null;
                                  setEditingCell(null);
                                }
                              }}
                              onBlur={() => {
                                if (cancelledInline.current) {
                                  cancelledInline.current = false;
                                  return;
                                }
                                void commitInlineEdit(row.original, false);
                              }}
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
          <div className="flex flex-wrap items-center gap-2 text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]">
            {totalItems !== undefined && (
              <span>{t('app.totalItems', { count: totalItems })}</span>
            )}
            <div className="ml-auto flex items-center gap-2">
              {(onPageSizeChange || clientSide) && (
                <div className="flex items-center gap-1.5">
                  <Select
                    aria-label={t('app.pageSize')}
                    value={String(clientSide ? effectivePageSize : pageSize)}
                    onChange={(e) => {
                      const size = Number(e.target.value);
                      if (clientSide) table.setPageSize(size);
                      else onPageSizeChange?.(size);
                    }}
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
              {(onPrevPage || clientSide) && (
                <Button size="md" variant="outline" disabled={clientSide ? !table.getCanPreviousPage() : !hasPrevPage} onClick={clientSide ? () => table.previousPage() : onPrevPage}>
                  {t('app.previousPage')}
                </Button>
              )}
              {(onNextPage || clientSide) && (
                <Button size="md" variant="outline" disabled={clientSide ? !table.getCanNextPage() : !hasNextPage} onClick={clientSide ? () => table.nextPage() : onNextPage}>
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
