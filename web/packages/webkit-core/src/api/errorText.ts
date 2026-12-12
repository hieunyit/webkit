import { isApiError } from './errors';

/**
 * O2: hiển thị lỗi theo `code` (API chỉ trả tiếng Anh). UI dịch qua key i18n:
 * - lỗi cấp problem: `errors.<code>` (namespace core); mã của module có tiền tố (`inventory.already_archived`)
 *   tra `errors.<phần sau dấu chấm>` trong namespace của module (`inventory:errors.already_archived`);
 * - lỗi trường: `validation.<code>`;
 * - thiếu key: thông điệp chung (`errors.generic` / `validation.invalid`). `detail`/`message` tiếng Anh của server
 *   chỉ là thông tin phụ (`detail`), không bao giờ là thông điệp chính.
 */
export type ErrorTranslate = (key: string, options?: Record<string, unknown>) => string;

const MISSING = '\u0000wk-missing';

/** Mã cũ còn có thể gặp trong một bản phát hành: chuẩn hoá về mã hiện hành (O1: chỉ còn etag_mismatch). */
const CODE_ALIASES: Record<string, string> = { precondition_failed: 'etag_mismatch' };

export function canonicalErrorCode(code: string): string {
  return CODE_ALIASES[code] ?? code;
}

let registered: ErrorTranslate | null = null;

/** Gắn bộ dịch mặc định (createWebkitI18n tự gọi) cho các hàm không có sẵn `t` (vd. applyProblemErrorsToForm). */
export function setErrorTranslator(t: ErrorTranslate | null): void {
  registered = t;
}

function tr(t: ErrorTranslate | undefined): ErrorTranslate | null {
  return t ?? registered;
}

function lookup(t: ErrorTranslate, key: string, params: Record<string, unknown> = {}, ns?: string): string | undefined {
  const out = t(key, { ...params, ...(ns ? { ns } : {}), defaultValue: MISSING });
  return out && out !== MISSING && out !== key ? out : undefined;
}

/** Thông điệp đã dịch của một mã lỗi cấp problem; undefined nếu bundle chưa có key. */
export function translateErrorCode(code: string, params: Record<string, unknown> = {}, t?: ErrorTranslate): string | undefined {
  const tt = tr(t);
  if (!tt || !code) return undefined;
  const c = canonicalErrorCode(code);
  const dot = c.indexOf('.');
  if (dot > 0) return lookup(tt, `errors.${c.slice(dot + 1)}`, params, c.slice(0, dot));
  return lookup(tt, `errors.${c}`, params);
}

function problemParams(problem: Record<string, unknown>): Record<string, unknown> {
  const p: Record<string, unknown> = {};
  if (typeof problem.required_permission === 'string') p.permission = problem.required_permission;
  if (typeof problem.required_role === 'string') p.role = problem.required_role;
  if (typeof problem.violating_count === 'number') p.count = problem.violating_count;
  if (typeof problem.count === 'number') p.count = problem.count;
  if (typeof problem.max === 'number') p.max = problem.max;
  if (typeof problem.conflicting_id === 'string') p.id = problem.conflicting_id;
  // Plugin: 409 dependency_disabled {missing[]}, plugin_required_by {required_by[]}.
  const list = problem.missing ?? problem.required_by;
  if (Array.isArray(list)) p.list = list.join(', ');
  if (typeof problem.plugin === 'string') p.plugin = problem.plugin;
  return p;
}

export interface DescribedError {
  /** Thông điệp chính, đã dịch theo ngôn ngữ giao diện. */
  message: string;
  /** Chi tiết kỹ thuật (thường là `detail` tiếng Anh của server) để hiện phụ/tooltip; không có nếu trùng message. */
  detail?: string;
  code?: string;
  requestId?: string;
}

/**
 * Mô tả một lỗi bất kỳ để hiển thị: ApiError → dịch theo `code` (kèm required_permission/required_role...),
 * lỗi JS thường → giữ `message` (lỗi tạo phía client, thường đã dịch sẵn).
 */
export function describeError(error: unknown, t?: ErrorTranslate): DescribedError {
  const tt = tr(t);
  const generic = (tt && lookup(tt, 'errors.generic')) || 'Error';
  if (isApiError(error)) {
    const problem = error.problem as unknown as Record<string, unknown>;
    const params = problemParams(problem);
    let message: string | undefined;
    if (tt && error.code === 'permission_denied') {
      if (typeof params.role === 'string') {
        const role = lookup(tt, `enums.role.${params.role}`) ?? params.role;
        message = lookup(tt, 'errors.permission_denied_role', { role });
      } else if (typeof params.permission === 'string') {
        message = lookup(tt, 'errors.permission_denied_permission', params);
      }
    }
    message = message ?? translateErrorCode(error.code, params, tt ?? undefined);
    if (!message && tt) message = lookup(tt, `errors.http_${error.status >= 500 ? '5xx' : error.status}`);
    message = message ?? generic;
    const raw = error.problem.detail || (tt ? undefined : error.problem.title);
    return {
      message,
      detail: raw && raw !== message ? raw : undefined,
      code: error.code,
      requestId: error.requestId || undefined,
    };
  }
  if (error instanceof Error) return { message: error.message || generic };
  if (typeof error === 'string' && error) return { message: error };
  return { message: generic };
}

/** Chỉ thông điệp chính đã dịch (cho toast/Alert một dòng). */
export function errorText(error: unknown, t?: ErrorTranslate): string {
  return describeError(error, t).message;
}

export interface FieldErrorLike {
  code?: string;
  message?: string;
  pointer?: string;
  parameter?: string;
  [extra: string]: unknown;
}

/** Thông điệp đã dịch của một lỗi trường (`validation.<code>`); thiếu key → `validation.invalid`. */
export function describeFieldError(fe: FieldErrorLike, t?: ErrorTranslate): string {
  const tt = tr(t);
  if (!tt) return fe.message || fe.code || 'invalid';
  const params: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(fe)) {
    if (!['code', 'message', 'pointer', 'parameter'].includes(k) && (typeof v === 'string' || typeof v === 'number')) params[k] = v;
  }
  const code = fe.code ? canonicalErrorCode(fe.code) : '';
  return (
    (code && lookup(tt, `validation.${code}`, params)) ||
    (code && translateErrorCode(code, params, tt)) ||
    lookup(tt, 'validation.invalid') ||
    fe.message ||
    code
  );
}
