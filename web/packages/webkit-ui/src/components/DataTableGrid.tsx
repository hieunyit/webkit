import React from 'react';
import { flexRender, type Cell, type ColumnSizingState, type Header, type Row, type Table, type Updater } from '@tanstack/react-table';
import { ArrowDown, ArrowUp, ArrowUpDown } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '../lib/cn';
import { Input } from './primitives';
import { LAYOUT_MAX_WIDTH, LAYOUT_MIN_WIDTH, SELECT_COL, headerText, metaOf } from './dataTableLayout';
import type { InlineEdit } from './useInlineEdit';

const RESIZE_STEP = 10;

/** Click/phím xuất phát từ phần tử tương tác bên trong dòng (nút, link, ô nhập...) thì không mở dòng. */
function isFromInteractive(target: EventTarget | null, row: HTMLElement): boolean {
  const el = target instanceof Element ? target.closest('button,a,input,select,textarea,label,[role="button"],[data-row-click-ignore]') : null;
  return Boolean(el && el !== row && row.contains(el));
}

type ColumnGeometry = {
  id: string;
  getIsPinned: () => false | 'left' | 'right';
  getSize: () => number;
  getStart: (p?: 'left' | 'right' | 'center') => number;
};
type CellStyle = (column: ColumnGeometry) => React.CSSProperties | undefined;

function createCellStyle(columnSizing: ColumnSizingState): CellStyle {
  // Chỉ cột chọn và cột người dùng đã kéo giãn mới có độ rộng cố định; còn lại bảng tự chia (khớp mockup).
  const explicitWidth = (id: string) => id === SELECT_COL || columnSizing[id] !== undefined;
  /**
   * Cột ghim: độ rộng cố định (= getSize) và `left` cộng dồn độ rộng các cột ghim đứng trước,
   * để nhiều cột ghim không chồng lên nhau khi cuộn ngang.
   */
  return (column) => {
    if (column.getIsPinned() === 'left') {
      const w = column.getSize();
      return { width: w, minWidth: w, maxWidth: w, left: column.getStart('left') };
    }
    return explicitWidth(column.id) ? { width: column.getSize() } : undefined;
  };
}

export function DataTableGrid<T extends { id: string }>({
  table,
  clientSide,
  enableSelection,
  onOrderByChange,
  toggleSort,
  onRowClick,
  onInlineEdit,
  inlineEdit,
  columnSizing,
  setColumnSizing,
}: {
  table: Table<T>;
  clientSide: boolean;
  enableSelection: boolean;
  onOrderByChange: ((nextOrderBy: string) => void) | undefined;
  toggleSort: (colId: string) => void;
  onRowClick: ((row: T) => void) | undefined;
  onInlineEdit: ((row: T, columnId: string, value: string) => Promise<void>) | undefined;
  inlineEdit: InlineEdit<T>;
  columnSizing: ColumnSizingState;
  setColumnSizing: (sizing: Updater<ColumnSizingState>) => void;
}) {
  const cellStyle = createCellStyle(columnSizing);
  return (
    <div className="wk-frame overflow-x-auto rounded-[var(--wk-r-3)] border border-[var(--wk-border)] bg-[var(--wk-surface)] [box-shadow:var(--wk-shadow-1)]">
      <table className="w-full border-separate border-spacing-0 text-left text-[length:var(--wk-text-sm)]">
        <thead>
          {table.getHeaderGroups().map((hg) => (
            <tr key={hg.id}>
              {hg.headers.map((header) => (
                <DataTableHeaderCell
                  key={header.id}
                  header={header}
                  clientSide={clientSide}
                  onOrderByChange={onOrderByChange}
                  toggleSort={toggleSort}
                  columnSizing={columnSizing}
                  setColumnSizing={setColumnSizing}
                  style={cellStyle(header.column)}
                />
              ))}
            </tr>
          ))}
        </thead>
        <tbody className="bg-[var(--wk-surface)]">
          {table.getRowModel().rows.map((row, rowIdx) => (
            <DataTableRow
              key={row.id}
              row={row}
              isLast={rowIdx === table.getRowModel().rows.length - 1}
              enableSelection={enableSelection}
              onRowClick={onRowClick}
              onInlineEdit={onInlineEdit}
              inlineEdit={inlineEdit}
              cellStyle={cellStyle}
            />
          ))}
        </tbody>
      </table>
    </div>
  );
}

function DataTableHeaderCell<T>({
  header,
  clientSide,
  onOrderByChange,
  toggleSort,
  columnSizing,
  setColumnSizing,
  style,
}: {
  header: Header<T, unknown>;
  clientSide: boolean;
  onOrderByChange: ((nextOrderBy: string) => void) | undefined;
  toggleSort: (colId: string) => void;
  columnSizing: ColumnSizingState;
  setColumnSizing: (sizing: Updater<ColumnSizingState>) => void;
  style: React.CSSProperties | undefined;
}) {
  const { t } = useTranslation('core');
  const sortable = Boolean((onOrderByChange || clientSide) && header.column.getCanSort());
  const sortDirection = header.column.getIsSorted();
  const isPinned = header.column.getIsPinned();
  return (
    <th
      scope="col"
      // Keeps the resize handle's label out of the column header name.
      aria-label={header.column.getCanResize() && typeof header.column.columnDef.header === 'string' ? header.column.columnDef.header : undefined}
      aria-sort={sortDirection === 'asc' ? 'ascending' : sortDirection === 'desc' ? 'descending' : 'none'}
      style={style}
      className={cn(
        'relative select-none whitespace-nowrap border-b border-[var(--wk-border)] bg-[var(--wk-subtle)] px-[var(--wk-cell-px)] py-3 text-[length:var(--wk-text-xs)] font-semibold tracking-[0.015em] text-[var(--wk-muted-fg)]',
        isPinned && 'sticky z-10 overflow-hidden text-ellipsis bg-[var(--wk-subtle)]',
        metaOf(header.column.columnDef).hideOnMobile && 'max-md:hidden',
      )}
    >
      <div className="flex items-center gap-1">
        {sortable ? (
          <button
            type="button"
            onClick={() => clientSide ? header.column.toggleSorting(undefined, false) : toggleSort(header.column.id)}
            className="inline-flex items-center gap-2 rounded-[var(--wk-r-1)] text-left transition-colors hover:text-[var(--wk-primary)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--wk-focus)]"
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
}

function DataTableRow<T extends { id: string }>({
  row,
  isLast,
  enableSelection,
  onRowClick,
  onInlineEdit,
  inlineEdit,
  cellStyle,
}: {
  row: Row<T>;
  isLast: boolean;
  enableSelection: boolean;
  onRowClick: ((row: T) => void) | undefined;
  onInlineEdit: ((row: T, columnId: string, value: string) => Promise<void>) | undefined;
  inlineEdit: InlineEdit<T>;
  cellStyle: CellStyle;
}) {
  const isSelected = row.getIsSelected();
  return (
    <tr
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
        'group transition-colors duration-150 hover:bg-[var(--wk-subtle)]',
        onRowClick &&
          'cursor-pointer focus-visible:outline-none focus-visible:[box-shadow:inset_0_0_0_2px_var(--wk-focus)]',
        isSelected && 'bg-[var(--wk-primary-soft)] hover:bg-[var(--wk-primary-soft)]',
      )}
    >
      {row.getVisibleCells().map((cell) => (
        <DataTableCell
          key={cell.id}
          row={row}
          cell={cell}
          isLast={isLast}
          isSelected={isSelected}
          style={cellStyle(cell.column)}
          inlineEdit={inlineEdit}
          editable={Boolean(onInlineEdit && metaOf(cell.column.columnDef).editable)}
        />
      ))}
    </tr>
  );
}

function DataTableCell<T extends { id: string }>({
  row,
  cell,
  isLast,
  isSelected,
  style,
  editable,
  inlineEdit,
}: {
  row: Row<T>;
  cell: Cell<T, unknown>;
  isLast: boolean;
  isSelected: boolean;
  style: React.CSSProperties | undefined;
  editable: boolean;
  inlineEdit: InlineEdit<T>;
}) {
  const { editingCell, setEditingCell, startEdit, cancelEdit, blurEdit, commitInlineEdit } = inlineEdit;
  const isPinned = cell.column.getIsPinned();
  const isEditing =
    editingCell?.rowId === row.original.id && editingCell.colId === cell.column.id;

  return (
    <td
      style={style}
      onDoubleClick={(e) => {
        if (!editable) return;
        e.stopPropagation();
        startEdit({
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
            : 'sticky z-10 overflow-hidden text-ellipsis bg-[var(--wk-surface)] transition-colors group-hover:bg-[var(--wk-subtle)]'),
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
              cancelEdit();
            }
          }}
          onBlur={() => blurEdit(row.original)}
          className="h-7 text-[length:var(--wk-text-xs)]"
        />
      ) : (
        flexRender(cell.column.columnDef.cell, cell.getContext())
      )}
    </td>
  );
}
