import type { ColumnDef, ColumnOrderState, ColumnPinningState, ColumnSizingState, VisibilityState } from '@tanstack/react-table';
import type { TableLayoutConfig } from '@hieunyit/webkit-core';

export interface TableColumnPrefs {
  visibility?: VisibilityState;
  order?: ColumnOrderState;
  sizing?: ColumnSizingState;
  pinning?: ColumnPinningState;
}

export const SELECT_COL = '__select';
const LAYOUT_COL_RE = /^[A-Za-z0-9_.:-]{1,64}$/;
const LAYOUT_MAX_COLS = 100;
export const LAYOUT_MIN_WIDTH = 40;
export const LAYOUT_MAX_WIDTH = 2000;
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

export function isLayout(x: unknown): x is TableLayoutConfig {
  return Boolean(x) && Array.isArray((x as { columns?: unknown }).columns);
}

export function columnIds<T>(columns: ColumnDef<T, any>[]): string[] {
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
export const headerText = (column: { id: string; columnDef: { header?: unknown } }) =>
  typeof column.columnDef.header === 'string' ? column.columnDef.header : column.id;
export const metaOf = (def: { meta?: unknown }) => (def.meta ?? {}) as DataTableColumnMeta;

export function defaultVisibility<T>(columns: ColumnDef<T, any>[]): VisibilityState {
  const ids = columnIds(columns);
  const out: VisibilityState = {};
  columns.filter((c) => c.id ?? (c as { accessorKey?: unknown }).accessorKey).forEach((c, i) => {
    if (metaOf(c).defaultHidden) out[ids[i]!] = false;
  });
  return out;
}
