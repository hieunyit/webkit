// Thao tác hàng loạt (đợt J): khai báo action (`defineBulkAction`), chia lô ≤200 id và chuẩn hoá kết quả
// theo từng dòng cho cả hai chế độ server: `all_or_nothing` (422 + errors[]) và `per_item` (200 + results[]).
// Spec 5.1 (M3): action sửa đối tượng đã có gửi `items: [{id, version}]` (`batchItems`), version lấy từ dòng
// (`version` hoặc `etag`). Version cũ → lỗi `etag_mismatch` của dòng đó (O1; `precondition_failed` cũ được chuẩn hoá về mã này); thử lại phải tải lại dòng trước.
import type { ComponentType, ReactNode } from 'react';
import type { WebkitApiClient } from '../api/client';
import { generateIdempotencyKey } from '../api/client';
import { isApiError } from '../api/errors';
import { canonicalErrorCode } from '../api/errorText';

/** Server nhận tối đa 200 id mỗi request; client tự chia lô. */
export const BULK_CHUNK_SIZE = 200;

/** "Chọn tất cả N kết quả" tải tối đa chừng này dòng (kèm version) qua endpoint danh sách rồi gửi theo lô. */
export const BULK_RESOLVE_MAX = 1000;

/** Một đối tượng của lô kèm version client đã đọc (If-Match theo từng đối tượng, spec 5.1). */
export interface BulkItemRef {
  id: string;
  version: number;
}

/**
 * Version của một dòng danh sách: trường `version` (số), hoặc `etag` dạng `"v12"` / `W/"v12"`.
 * Không có thì `undefined` (dòng đó không gửi được tới action cần version).
 */
export function rowVersion(row: unknown): number | undefined {
  const r = row as { version?: unknown; etag?: unknown } | null | undefined;
  if (typeof r?.version === 'number' && Number.isInteger(r.version) && r.version > 0) return r.version;
  if (typeof r?.etag === 'string') {
    const m = /^(?:W\/)?"v(\d+)"$/.exec(r.etag.trim());
    if (m) return Number(m[1]);
  }
  return undefined;
}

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
  /** Id của lô hiện tại (≤ BULK_CHUNK_SIZE). */
  ids: string[];
  /** `ids` kèm version của từng dòng: body `{items}` của action sửa đối tượng đã có (`batchItems`). */
  items: BulkItemRef[];
  /** Các dòng tương ứng `ids`. */
  rows: T[];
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
  /**
   * Cho phép chạy trên "tất cả N kết quả khớp bộ lọc": các dòng (kèm version) được tải qua endpoint danh sách
   * (`useBulkTable({ loadAll })`) rồi gửi theo lô như dòng đã chọn. Server không nhận `filter` (không mang version).
   */
  supportsFilter?: boolean;
  /**
   * Action sửa đối tượng đã có, cần version từng dòng (mặc định true). Dòng thiếu version bị báo lỗi
   * `if_match_required` mà không gửi. false: action chỉ tạo mới (vd. thêm thành viên) và gửi `ids`.
   */
  versioned?: boolean;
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
  return Object.freeze({ mode: 'all_or_nothing' as BulkMode, confirm: true, versioned: true, ...def });
}

/** Phần đích của body endpoint lô sửa đối tượng đã có: `{ items: [{id, version}] }` (spec 5.1). */
export function batchItems(ctx: Pick<BulkRunContext, 'items'>): { items: BulkItemRef[] } {
  return { items: ctx.items };
}

export interface BulkPage<T> {
  items: T[];
  next_page_token?: string | null;
  total_size?: number | null;
}

export interface BulkLoadResult<T> {
  rows: T[];
  /** Tổng số khớp (từ `total_size`, hoặc số dòng đã tải); lớn hơn `rows.length` khi vượt `max`. */
  total: number;
}

/**
 * Tải mọi dòng của một danh sách phân trang (tối đa `max`), dùng cho "chọn tất cả N" và tải lại trước khi thử lại.
 * `fetchPage(pageToken)` gọi endpoint danh sách với cùng bộ lọc, `page_size` 200.
 */
export async function collectPages<T>(
  fetchPage: (pageToken?: string) => Promise<BulkPage<T>>,
  max = BULK_RESOLVE_MAX,
): Promise<BulkLoadResult<T>> {
  const rows: T[] = [];
  let token: string | undefined;
  let total: number | undefined;
  do {
    const page = await fetchPage(token);
    rows.push(...page.items);
    if (typeof page.total_size === 'number') total = page.total_size;
    token = page.next_page_token || undefined;
  } while (token && rows.length <= max);
  return { rows: rows.slice(0, max), total: Math.max(total ?? 0, token ? rows.length + 1 : rows.length) };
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
      code: typeof r.code === 'string' ? canonicalErrorCode(r.code) : undefined,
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
          code: typeof e.code === 'string' ? canonicalErrorCode(e.code) : err.code,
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
  /** Lỗi trước khi gửi (vd. "chọn tất cả" khớp quá `BULK_RESOLVE_MAX`: `batch_too_large` kèm `count`/`max`). */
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
  chunkSize?: number;
  signal?: AbortSignal;
  onProgress?: (p: BulkProgress) => void;
}

/**
 * Chạy action theo lô ≤200 dòng, tuần tự, báo tiến độ. Action `versioned` (mặc định) gửi `items` kèm version của
 * từng dòng; dòng thiếu version bị báo `if_match_required` mà không gửi. Không ném lỗi: mọi lỗi được quy về kết quả
 * từng dòng.
 */
export async function runBulk<T, P>(opts: RunBulkOptions<T, P>): Promise<BulkRunSummary> {
  const { api, action, params, signal } = opts;
  const versioned = action.versioned !== false;
  const applicable = action.appliesTo ? opts.rows.filter(action.appliesTo) : opts.rows;
  const items: BulkItemResult[] = [];
  const rows = versioned
    ? applicable.filter((r) => {
        if (rowVersion(r) !== undefined) return true;
        items.push({ id: opts.getId(r), status: 'error', code: 'if_match_required' });
        return false;
      })
    : applicable;
  const chunks = chunkIds(rows, opts.chunkSize ?? BULK_CHUNK_SIZE);
  const total = applicable.length;
  opts.onProgress?.({ done: items.length, total });
  for (const chunk of chunks) {
    const ids = chunk.map(opts.getId);
    if (signal?.aborted) {
      items.push(...ids.map((id) => ({ id, status: 'skipped' as const, code: 'cancelled' })));
      continue;
    }
    const refs = versioned ? chunk.map((r, i) => ({ id: ids[i]!, version: rowVersion(r)! })) : [];
    try {
      const data = await action.run({ api, ids, items: refs, rows: chunk, params, idempotencyKey: generateIdempotencyKey() });
      items.push(...normalizeBulkSuccess(ids, data));
    } catch (err) {
      items.push(...normalizeBulkError(ids, err));
    }
    opts.onProgress?.({ done: items.length, total });
  }
  return summarize(items);
}
