// Thao tác hàng loạt (đợt J): khai báo action (`defineBulkAction`), chia lô ≤200 id và chuẩn hoá kết quả
// theo từng dòng cho cả hai chế độ server: `all_or_nothing` (422 + errors[]) và `per_item` (200 + results[]).
import type { ComponentType, ReactNode } from 'react';
import type { WebkitApiClient } from '../api/client';
import { generateIdempotencyKey } from '../api/client';
import { isApiError } from '../api/errors';

/** Server nhận tối đa 200 id mỗi request; client tự chia lô. */
export const BULK_CHUNK_SIZE = 200;

/**
 * - `all_or_nothing` (mặc định): một transaction; 422 kèm `errors[]` theo id, các id còn lại không được áp dụng.
 * - `per_item`: 200 kèm `results[]` `{id, status: ok|error, code, message}`.
 */
export type BulkMode = 'all_or_nothing' | 'per_item';

export type BulkItemStatus = 'ok' | 'error' | 'skipped';

export interface BulkItemResult {
  id: string;
  status: BulkItemStatus;
  code?: string;
  message?: string;
}

export interface BulkConfirmOptions {
  /** Tiêu đề hộp xác nhận (mặc định: nhãn action). */
  title?: string;
  description?: string;
  /** Nút xác nhận màu đỏ (mặc định true). */
  danger?: boolean;
  /** Bắt người dùng gõ lại chuỗi này trước khi chạy. */
  requireText?: string;
}

export interface BulkRunContext<T = unknown, P = unknown> {
  api: WebkitApiClient;
  /** Id của lô hiện tại (≤ BULK_CHUNK_SIZE); rỗng khi chạy theo bộ lọc. */
  ids: string[];
  /** Các dòng tương ứng `ids` (để dựng body cần thêm trường, vd. `version`). */
  rows: T[];
  /** Có khi người dùng chọn "tất cả N kết quả" và action `supportsFilter`: gửi filter thay cho ids. */
  filter?: Record<string, string | string[]>;
  params: P;
  /** Khoá idempotency riêng cho từng lô (gửi qua `Idempotency-Key`). */
  idempotencyKey: string;
}

export interface BulkParamsFormProps<P> {
  value: P;
  onChange: (next: P) => void;
}

export interface BulkActionDefinition<T = any, P = any> {
  /** Duy nhất trong bảng. */
  id: string;
  /** Nhãn đã dịch, hoặc key i18n trong namespace của module (action đóng góp qua slot). */
  label: string;
  icon?: ComponentType<{ className?: string }>;
  /** Quyền cần có; thiếu quyền thì nút hiện nhưng bị vô hiệu kèm lý do. */
  permission?: string;
  mode?: BulkMode;
  /** false = chạy ngay; true/obj = hỏi xác nhận trước (mặc định true). */
  confirm?: boolean | BulkConfirmOptions;
  /** Cho phép gửi bộ lọc thay cho danh sách id khi người dùng chọn "tất cả N kết quả". */
  supportsFilter?: boolean;
  variant?: 'primary' | 'secondary' | 'outline' | 'ghost' | 'danger';
  /** Dòng nào áp dụng được (vd. chỉ job đang chạy mới huỷ được); dòng khác bị bỏ qua trước khi gửi. */
  appliesTo?: (row: T) => boolean;
  /** Tham số chung cho cả lô (vd. lý do, nhãn mới) — vẽ trong hộp xác nhận. */
  initialParams?: P;
  paramsForm?: (props: BulkParamsFormProps<P>) => ReactNode;
  /** Trả lỗi (chuỗi) nếu tham số chưa hợp lệ; nút xác nhận bị khoá. */
  validateParams?: (params: P) => string | undefined;
  /** Gọi API cho MỘT lô. Ném ApiError khi server trả lỗi (client làm việc này sẵn). */
  run: (ctx: BulkRunContext<T, P>) => Promise<unknown>;
}

/** Action đóng góp qua slot `list.bulkActions`: thêm danh sách `tables` (tableId của DataTable) áp dụng. */
export interface BulkActionContribution<T = any, P = any> extends BulkActionDefinition<T, P> {
  tables: string[];
}

export function defineBulkAction<T = any, P = any>(def: BulkActionContribution<T, P>): BulkActionContribution<T, P>;
export function defineBulkAction<T = any, P = any>(def: BulkActionDefinition<T, P>): BulkActionDefinition<T, P>;
/** Khai báo action hàng loạt (kiểm tra cơ bản lúc khai báo). Dùng trong trang (`useBulkTable`) hoặc slot `list.bulkActions`. */
export function defineBulkAction<T, P>(def: BulkActionDefinition<T, P>): BulkActionDefinition<T, P> {
  if (!def.id || typeof def.id !== 'string') throw new Error('defineBulkAction: thiếu id');
  if (typeof def.run !== 'function') throw new Error(`defineBulkAction "${def.id}": run phải là hàm`);
  return Object.freeze({ mode: 'all_or_nothing' as BulkMode, confirm: true, ...def });
}

/** Phần đích của body endpoint lô: `{ filter }` khi chạy theo bộ lọc, ngược lại `{ ids }`. */
export function batchTarget(ctx: Pick<BulkRunContext, 'ids' | 'filter'>): { ids: string[] } | { filter: Record<string, string | string[]> } {
  return ctx.filter ? { filter: ctx.filter } : { ids: ctx.ids };
}

export function chunkIds<X>(items: X[], size = BULK_CHUNK_SIZE): X[][] {
  const out: X[][] = [];
  for (let i = 0; i < items.length; i += size) out.push(items.slice(i, i + size));
  return out;
}

interface RawError {
  id?: unknown;
  pointer?: unknown;
  code?: unknown;
  message?: unknown;
}

/** Tìm id của một phần tử lỗi: `id`, hoặc `pointer` dạng `/ids/3` hay `/items/3` (vị trí trong lô). */
function errorId(e: RawError, chunkIds: string[]): string | undefined {
  if (typeof e.id === 'string' && chunkIds.includes(e.id)) return e.id;
  if (typeof e.pointer === 'string') {
    const m = /^\/(?:ids|items)\/(\d+)/.exec(e.pointer);
    if (m) return chunkIds[Number(m[1])];
  }
  return undefined;
}

/** Chuẩn hoá phản hồi 2xx của một lô thành kết quả theo dòng. */
export function normalizeBulkSuccess(ids: string[], data: unknown): BulkItemResult[] {
  const results = (data as { results?: unknown } | null | undefined)?.results;
  if (!Array.isArray(results)) return ids.map((id) => ({ id, status: 'ok' }));
  const byId = new Map<string, BulkItemResult>();
  for (const r of results as Array<Record<string, unknown>>) {
    if (typeof r?.id !== 'string') continue;
    const ok = r.status === 'ok';
    byId.set(r.id, {
      id: r.id,
      status: ok ? 'ok' : 'error',
      code: typeof r.code === 'string' ? r.code : undefined,
      message: typeof r.message === 'string' ? r.message : undefined,
    });
  }
  // Server không nhắc tới id nào thì coi như thành công (chế độ per_item luôn trả đủ).
  return ids.map((id) => byId.get(id) ?? { id, status: 'ok' });
}

/** Chuẩn hoá lỗi của một lô. 422 có errors[] theo id → lỗi từng dòng, các dòng còn lại `skipped` (đã rollback). */
export function normalizeBulkError(ids: string[], err: unknown): BulkItemResult[] {
  if (isApiError(err)) {
    const problem = err.problem as { errors?: unknown; failed_ids?: unknown };
    const perId = new Map<string, BulkItemResult>();
    if (err.status === 422 && Array.isArray(problem.errors)) {
      for (const e of problem.errors as RawError[]) {
        const id = errorId(e, ids);
        if (!id) continue;
        perId.set(id, {
          id,
          status: 'error',
          code: typeof e.code === 'string' ? e.code : err.code,
          message: typeof e.message === 'string' ? e.message : undefined,
        });
      }
      if (Array.isArray(problem.failed_ids)) {
        for (const id of problem.failed_ids) {
          if (typeof id === 'string' && ids.includes(id) && !perId.has(id)) {
            perId.set(id, { id, status: 'error', code: err.code });
          }
        }
      }
    }
    if (perId.size > 0) {
      return ids.map((id) => perId.get(id) ?? { id, status: 'skipped', code: 'rolled_back' });
    }
    const message = err.problem.detail || err.problem.title || err.message;
    return ids.map((id) => ({ id, status: 'error', code: err.code, message }));
  }
  const message = err instanceof Error ? err.message : String(err);
  return ids.map((id) => ({ id, status: 'error', code: 'network_error', message }));
}

export interface BulkProgress {
  done: number;
  total: number;
}

export interface BulkRunSummary {
  items: BulkItemResult[];
  ok: number;
  failed: number;
  skipped: number;
  /** Chạy theo bộ lọc: server có thể chỉ trả số dòng bị ảnh hưởng. */
  affected?: number;
  /** Lỗi cả request khi chạy theo bộ lọc (vd. `batch_too_large` kèm `count`/`max`). */
  error?: { code: string; message?: string; count?: number; max?: number };
}

export function summarize(items: BulkItemResult[]): BulkRunSummary {
  let ok = 0;
  let failed = 0;
  let skipped = 0;
  for (const i of items) {
    if (i.status === 'ok') ok++;
    else if (i.status === 'error') failed++;
    else skipped++;
  }
  return { items, ok, failed, skipped };
}

export interface RunBulkOptions<T, P> {
  api: WebkitApiClient;
  action: BulkActionDefinition<T, P>;
  rows: T[];
  getId: (row: T) => string;
  params: P;
  filter?: Record<string, string | string[]>;
  chunkSize?: number;
  signal?: AbortSignal;
  onProgress?: (p: BulkProgress) => void;
}

/**
 * Chạy action: theo bộ lọc (một request) hoặc theo lô ≤200 id, tuần tự, báo tiến độ.
 * Không ném lỗi: mọi lỗi được quy về kết quả từng dòng.
 */
export async function runBulk<T, P>(opts: RunBulkOptions<T, P>): Promise<BulkRunSummary> {
  const { api, action, params, signal } = opts;
  if (opts.filter && action.supportsFilter) {
    opts.onProgress?.({ done: 0, total: 1 });
    try {
      const data = await action.run({ api, ids: [], rows: [], filter: opts.filter, params, idempotencyKey: generateIdempotencyKey() });
      const results = (data as { results?: unknown } | null)?.results;
      const ids = Array.isArray(results)
        ? (results as Array<{ id?: unknown }>).map((r) => r.id).filter((x): x is string => typeof x === 'string')
        : [];
      const s = summarize(normalizeBulkSuccess(ids, data));
      const affected = (data as { affected?: unknown } | null)?.affected;
      if (typeof affected === 'number') s.affected = affected;
      opts.onProgress?.({ done: 1, total: 1 });
      return s;
    } catch (err) {
      const s = summarize([]);
      if (isApiError(err)) {
        const p = err.problem as { count?: unknown; max?: unknown };
        s.error = { code: err.code, message: err.problem.detail || err.problem.title };
        if (typeof p.count === 'number') s.error.count = p.count;
        if (typeof p.max === 'number') s.error.max = p.max;
      } else {
        s.error = { code: 'network_error', message: err instanceof Error ? err.message : String(err) };
      }
      opts.onProgress?.({ done: 1, total: 1 });
      return s;
    }
  }

  const rows = action.appliesTo ? opts.rows.filter(action.appliesTo) : opts.rows;
  const chunks = chunkIds(rows, opts.chunkSize ?? BULK_CHUNK_SIZE);
  const total = rows.length;
  const items: BulkItemResult[] = [];
  opts.onProgress?.({ done: 0, total });
  for (const chunk of chunks) {
    const ids = chunk.map(opts.getId);
    if (signal?.aborted) {
      items.push(...ids.map((id) => ({ id, status: 'skipped' as const, code: 'cancelled' })));
      continue;
    }
    try {
      const data = await action.run({ api, ids, rows: chunk, params, idempotencyKey: generateIdempotencyKey() });
      items.push(...normalizeBulkSuccess(ids, data));
    } catch (err) {
      items.push(...normalizeBulkError(ids, err));
    }
    opts.onProgress?.({ done: items.length, total });
  }
  return summarize(items);
}
