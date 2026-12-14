import { ApiError, ERROR_CODES, parseRetryAfter } from './errors';
import { fallbackErrorCode, isSamePageOrigin, sleep } from './shared';
import type { ApiProblem, JobItem, ListQueryParams } from './types';
import { fillPath, type PathsFor, type TypedInitFor, type TypedResponse } from './typed';

export interface ApiClientHooks {
  onUnauthenticated?: (error: ApiError) => void;
  onReauthRequired?: (error: ApiError) => Promise<boolean>;
  onPrivacyNoticeRequired?: (error: ApiError) => Promise<boolean>;
  /** Gọi khi 429 và client KHÔNG tự gửi lại nữa (hết lượt, chờ quá lâu, hoặc request không an toàn để gửi lại). */
  onRateLimited?: (error: ApiError, retryAfterSeconds: number) => void;
  /** Gọi ngay trước mỗi lần chờ để tự gửi lại sau 429 (dùng để hiện toast "Đang chờ…"). */
  onRateLimitWait?: (retryAfterSeconds: number, info: { attempt: number; maxAttempts: number }) => void;
  onMaintenance?: (error: ApiError) => void;
  getLocale?: () => string;
}

export interface ApiRequestOptions {
  method?: 'GET' | 'POST' | 'PATCH' | 'PUT' | 'DELETE';
  body?: unknown;
  query?: ListQueryParams;
  headers?: Record<string, string>;
  ifMatch?: string;
  ifNoneMatch?: string;
  idempotencyKey?: string;
  autoIdempotency?: boolean;
  background?: boolean;
  accept?: string;
  signal?: AbortSignal;
  skipErrorHooks?: boolean;
  /** Nội bộ: bỏ qua hook reauth/privacy ở lần thử lại để tránh lặp vô hạn nhưng vẫn chạy 401/429/503. */
  skipReauthHook?: boolean;
  skipPrivacyHook?: boolean;
  /** Mặc định bật: tự chờ Retry-After rồi gửi lại 429 (GET, hoặc request có Idempotency-Key). false để tắt. */
  retryOn429?: boolean;
  /** Nội bộ: đếm số lần/tổng thời gian đã chờ sau 429. */
  rateLimitState?: { attempts: number; waitedMs: number };
}

/** Tiến độ của api.upload: số byte đã gửi / tổng (total = 0 khi trình duyệt không biết), percent 0–100. */
export interface UploadProgress {
  loaded: number;
  total: number;
  percent: number;
}

export interface UploadOptions {
  /** Gọi mỗi khi có tiến độ gửi (XHR upload.onprogress). */
  onProgress?: (progress: UploadProgress) => void;
  /** Huỷ upload: Promise bị từ chối với DOMException AbortError. */
  signal?: AbortSignal;
  /** Thời gian tối đa cho upload (ms). */
  timeoutMs?: number;
  /** Mặc định tự sinh; truyền lại cùng khoá khi "thử lại" để server trả lại kết quả cũ thay vì lưu hai lần. */
  idempotencyKey?: string;
  method?: 'POST' | 'PUT';
  skipErrorHooks?: boolean;
  /** Nội bộ: tránh lặp vô hạn reauth/privacy khi thử lại nhưng không chặn hook 401/429/503. */
  skipReauthHook?: boolean;
  skipPrivacyHook?: boolean;
  /** Mặc định bật: tự chờ Retry-After rồi gửi lại 429 (vì upload luôn có Idempotency-Key). */
  retryOn429?: boolean;
  /** Nội bộ: đếm số lần/tổng thời gian đã chờ sau 429. */
  rateLimitState?: { attempts: number; waitedMs: number };
}

/** Giới hạn tự gửi lại sau 429: tối đa 2 lần, tổng thời gian chờ không quá 30 giây. */
export const RATE_LIMIT_MAX_RETRIES = 2;
export const RATE_LIMIT_MAX_TOTAL_WAIT_MS = 30_000;
const ETAG_CACHE_MAX = 500;

function normalizeEtagKey(path: string): string {
  const base = path.split('?')[0] ?? path;
  const lastSlash = base.lastIndexOf('/');
  const colon = base.lastIndexOf(':');
  return colon > lastSlash ? base.slice(0, colon) : base;
}

export interface ApiResult<T> {
  data: T;
  status: number;
  etag?: string;
  requestId?: string;
  location?: string;
  replayed?: boolean;
}

export function serializeQuery(query?: ListQueryParams): string {
  if (!query) return '';
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(query)) {
    if (value === undefined || value === null || value === '') continue;
    if (key === 'label' && Array.isArray(value)) {
      for (const l of value) {
        if (l) params.append('label', l);
      }
      continue;
    }
    if (key === 'attrs' && typeof value === 'object' && !Array.isArray(value)) {
      for (const [ak, av] of Object.entries(value)) {
        if (av !== undefined && av !== '') params.append(`attrs.${ak}`, av);
      }
      continue;
    }
    if (Array.isArray(value)) {
      if (value.length > 0) params.set(key, value.join(','));
      continue;
    }
    params.set(key, String(value));
  }
  const str = params.toString();
  return str ? `?${str}` : '';
}

export function generateIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  return 'xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx'.replace(/[xy]/g, (c) => {
    const r = (Math.random() * 16) | 0;
    const v = c === 'x' ? r : (r & 0x3) | 0x8;
    return v.toString(16);
  });
}

function isMutatingMethod(method: string): boolean {
  return method === 'POST' || method === 'PATCH' || method === 'PUT' || method === 'DELETE';
}

export class WebkitApiClient {
  private baseUrl: string;
  private csrfToken: string | null = null;
  private etagCache = new Map<string, string>();
  private hooks: ApiClientHooks = {};
  private fetchImpl: typeof fetch;
  private xhrImpl: () => XMLHttpRequest;

  constructor(options?: { baseUrl?: string; fetchImpl?: typeof fetch; hooks?: ApiClientHooks; xhrImpl?: () => XMLHttpRequest }) {
    this.baseUrl = (options?.baseUrl ?? '/api/v1').replace(/\/$/, '');
    this.fetchImpl = options?.fetchImpl ?? ((...args) => globalThis.fetch(...args));
    this.xhrImpl = options?.xhrImpl ?? (() => new XMLHttpRequest());
    if (options?.hooks) {
      this.hooks = options.hooks;
    }
  }

  setHooks(hooks: ApiClientHooks): void {
    this.hooks = { ...this.hooks, ...hooks };
  }

  setCsrfToken(token: string | null): void {
    this.csrfToken = token;
  }

  getCsrfToken(): string | null {
    return this.csrfToken;
  }

  getCachedEtag(path: string): string | undefined {
    return this.etagCache.get(normalizeEtagKey(path));
  }

  setCachedEtag(path: string, etag: string): void {
    const key = normalizeEtagKey(path);
    if (this.etagCache.has(key)) {
      this.etagCache.delete(key);
    } else if (this.etagCache.size >= ETAG_CACHE_MAX) {
      const oldest = this.etagCache.keys().next().value;
      if (oldest !== undefined) this.etagCache.delete(oldest);
    }
    this.etagCache.set(key, etag);
  }

  clearEtagCache(): void {
    this.etagCache.clear();
  }

  getBaseUrl(): string {
    return this.baseUrl;
  }

  /** URL của path; từ chối URL tuyệt đối khác origin với baseUrl, vì request mang cookie phiên và Csrf-Token (PSR3 #8). */
  private resolveUrl(path: string): string {
    const url = /^[a-z][a-z\d+.-]*:\/\//i.test(path) ? path : `${this.baseUrl}${path.startsWith('/') ? path : `/${path}`}`;
    const page = globalThis.location?.href ?? 'http://localhost';
    if (new URL(url, page).origin !== new URL(this.baseUrl || '/', page).origin) throw new TypeError(`Cross-origin URL refused: ${path}`);
    return url;
  }

  async requestRaw<T>(path: string, options: ApiRequestOptions = {}): Promise<ApiResult<T>> {
    const method = options.method ?? 'GET';
    const fullUrl = `${this.resolveUrl(path)}${serializeQuery(options.query)}`;

    const headers: Record<string, string> = {
      Accept: options.accept ?? 'application/json',
      'Accept-Language': this.hooks.getLocale?.() ?? 'vi',
      ...(options.headers ?? {}),
    };

    if (options.background) {
      headers['Background-Request'] = 'true';
    }

    const sameOrigin = isSamePageOrigin(fullUrl);
    if (isMutatingMethod(method) && this.csrfToken && sameOrigin) {
      headers['Csrf-Token'] = this.csrfToken;
    }

    const etagKey = path.split('?')[0] ?? path;
    // Spec 5.1: every write on an existing object carries If-Match: PATCH, PUT, DELETE and custom methods
    // (POST /users/{id}:lock matches the ETag cached for /users/{id}; a nested DELETE falls back to its parent).
    const customBase = etagKey.includes(':') ? etagKey.slice(0, etagKey.lastIndexOf(':')) : etagKey;
    const parentKey = customBase.slice(0, customBase.lastIndexOf('/'));
    const needsIfMatch = method === 'PATCH' || method === 'PUT' || method === 'DELETE' || (method === 'POST' && etagKey !== customBase);
    const ifMatch =
      options.ifMatch ??
      (needsIfMatch ? (this.etagCache.get(etagKey) ?? this.etagCache.get(customBase) ?? (method === 'DELETE' ? this.etagCache.get(parentKey) : undefined)) : undefined);
    if (ifMatch) {
      headers['If-Match'] = ifMatch;
    }

    if (options.ifNoneMatch) {
      headers['If-None-Match'] = options.ifNoneMatch;
    }

    const shouldSetIdempotency =
      options.idempotencyKey !== undefined ||
      (method === 'POST' && options.autoIdempotency !== false && !path.includes('/auth/'));
    if (shouldSetIdempotency) {
      headers['Idempotency-Key'] = options.idempotencyKey ?? generateIdempotencyKey();
    }

    let bodyInit: BodyInit | undefined;
    if (options.body !== undefined) {
      if (typeof FormData !== 'undefined' && options.body instanceof FormData) {
        bodyInit = options.body;
      } else {
        headers['Content-Type'] =
          headers['Content-Type'] ??
          (method === 'PATCH' ? 'application/merge-patch+json' : 'application/json');
        bodyInit = JSON.stringify(options.body);
      }
    }

    let response: Response;
    try {
      response = await this.fetchImpl(fullUrl, {
        method,
        headers,
        body: bodyInit,
        credentials: sameOrigin ? 'same-origin' : 'omit',
        signal: options.signal,
      });
    } catch (err) {
      if (
        options.signal?.aborted ||
        (err instanceof DOMException && err.name === 'AbortError') ||
        (err instanceof Error && err.name === 'AbortError')
      ) {
        throw err;
      }
      const problem: ApiProblem = {
        type: 'about:blank',
        title: 'Network error',
        status: 0,
        code: ERROR_CODES.NETWORK_ERROR,
        request_id: '',
        detail: err instanceof Error ? err.message : 'Unable to reach server',
      };
      throw new ApiError({ status: 0, problem, isNetworkError: true });
    }

    const requestId = response.headers.get('Request-Id') ?? undefined;
    const etag = response.headers.get('ETag') ?? undefined;
    const location = response.headers.get('Location') ?? undefined;
    const replayed = response.headers.get('Idempotent-Replayed') === 'true';

    // ETag của lệnh ghi dạng POST /users/{id}:lock là phiên bản mới của /users/{id}; còn GET ...:count, :preview là một
    // biểu diễn khác, lưu vào khoá của tài nguyên gốc sẽ làm lần ghi sau gửi sai If-Match (412).
    if (etag && (method !== 'GET' || etagKey === customBase)) {
      this.setCachedEtag(etagKey, etag);
    }

    if (response.status === 204 || response.status === 304) {
      return { data: undefined as T, status: response.status, etag, requestId, location, replayed };
    }

    const contentType = response.headers.get('Content-Type') ?? '';

    if (!response.ok) {
      let problem: ApiProblem;
      if (contentType.includes('application/problem+json') || contentType.includes('application/json')) {
        try {
          const parsed = (await response.json()) as Partial<ApiProblem>;
          problem = {
            type: parsed.type ?? 'about:blank',
            title: parsed.title ?? response.statusText,
            status: parsed.status ?? response.status,
            code: parsed.code ?? ERROR_CODES.INTERNAL,
            detail: parsed.detail,
            instance: parsed.instance,
            request_id: parsed.request_id ?? requestId ?? '',
            errors: parsed.errors,
            required_permission: parsed.required_permission,
            conflicting_id: parsed.conflicting_id,
            violating_count: parsed.violating_count,
            ...parsed,
          };
        } catch {
          problem = {
            type: 'about:blank',
            title: response.statusText || 'Error',
            status: response.status,
            code: ERROR_CODES.INTERNAL,
            request_id: requestId ?? '',
          };
        }
      } else {
        problem = {
          type: 'about:blank',
          title: response.statusText || 'Error',
          status: response.status,
          code: fallbackErrorCode(response.status),
          request_id: requestId ?? '',
        };
      }

      const retryAfterSeconds = parseRetryAfter(response.headers.get('Retry-After'));
      const apiError = new ApiError({
        status: response.status,
        problem,
        requestId: problem.request_id ?? requestId,
        retryAfterSeconds,
        etag,
      });

      if (!options.skipErrorHooks) {
        if (response.status === 401) {
          this.hooks.onUnauthenticated?.(apiError);
        } else if (
          response.status === 403 &&
          problem.code === ERROR_CODES.REAUTH_REQUIRED &&
          !options.skipReauthHook &&
          this.hooks.onReauthRequired
        ) {
          const reauthenticated = await this.hooks.onReauthRequired(apiError);
          if (reauthenticated) {
            return this.requestRaw<T>(path, {
              ...options,
              idempotencyKey: headers['Idempotency-Key'],
              skipReauthHook: true,
            });
          }
        } else if (
          response.status === 403 &&
          problem.code === ERROR_CODES.PRIVACY_NOTICE_REQUIRED &&
          !options.skipPrivacyHook &&
          this.hooks.onPrivacyNoticeRequired
        ) {
          const acknowledged = await this.hooks.onPrivacyNoticeRequired(apiError);
          if (acknowledged) {
            return this.requestRaw<T>(path, {
              ...options,
              idempotencyKey: headers['Idempotency-Key'],
              skipPrivacyHook: true,
            });
          }
        } else if (response.status === 429) {
          const waitSeconds = retryAfterSeconds ?? 1;
          const state = options.rateLimitState ?? { attempts: 0, waitedMs: 0 };
          const waitMs = Math.max(0, waitSeconds) * 1000;
          const safeToRetry = method === 'GET' || Boolean(headers['Idempotency-Key']);
          if (
            options.retryOn429 !== false &&
            safeToRetry &&
            state.attempts < RATE_LIMIT_MAX_RETRIES &&
            state.waitedMs + waitMs <= RATE_LIMIT_MAX_TOTAL_WAIT_MS
          ) {
            this.hooks.onRateLimitWait?.(waitSeconds, {
              attempt: state.attempts + 1,
              maxAttempts: RATE_LIMIT_MAX_RETRIES,
            });
            await sleep(waitMs, options.signal);
            return this.requestRaw<T>(path, {
              ...options,
              idempotencyKey: headers['Idempotency-Key'],
              rateLimitState: { attempts: state.attempts + 1, waitedMs: state.waitedMs + waitMs },
            });
          }
          this.hooks.onRateLimited?.(apiError, waitSeconds);
        } else if (response.status === 503 && apiError.problem.is_maintenance === true) {
          // Chỉ chế độ bảo trì mới che cả ứng dụng; 503 khác (quá tải, hết giờ truy vấn) là lỗi của riêng yêu cầu đó.
          this.hooks.onMaintenance?.(apiError);
        }
      }

      throw apiError;
    }

    let data: T;
    if (contentType.includes('application/json')) {
      data = (await response.json()) as T;
      if (data && typeof data === 'object' && 'csrf_token' in data) {
        const token = (data as { csrf_token?: unknown }).csrf_token;
        if (typeof token === 'string' && token.length > 0) {
          this.csrfToken = token;
        }
      }
    } else {
      data = (await response.text()) as unknown as T;
    }

    return { data, status: response.status, etag, requestId, location, replayed };
  }

  async get<T>(path: string, query?: ListQueryParams, options?: Omit<ApiRequestOptions, 'method' | 'query'>): Promise<T> {
    const res = await this.requestRaw<T>(path, { ...options, method: 'GET', query });
    return res.data;
  }

  async post<T>(path: string, body?: unknown, options?: Omit<ApiRequestOptions, 'method' | 'body'>): Promise<T> {
    const res = await this.requestRaw<T>(path, { ...options, method: 'POST', body });
    return res.data;
  }

  async patch<T>(path: string, body?: unknown, options?: Omit<ApiRequestOptions, 'method' | 'body'>): Promise<T> {
    const res = await this.requestRaw<T>(path, { ...options, method: 'PATCH', body });
    return res.data;
  }

  async put<T>(path: string, body?: unknown, options?: Omit<ApiRequestOptions, 'method' | 'body'>): Promise<T> {
    const res = await this.requestRaw<T>(path, { ...options, method: 'PUT', body });
    return res.data;
  }

  async delete<T = void>(path: string, options?: Omit<ApiRequestOptions, 'method'>): Promise<T> {
    const res = await this.requestRaw<T>(path, { ...options, method: 'DELETE' });
    return res.data;
  }

  /** Gọi có kiểu theo OpenAPI: path/method/body/response/query đều được kiểm ở compile time. */
  private async typedCall<M extends 'get' | 'post' | 'put' | 'patch' | 'delete', P extends PathsFor<M>>(
    method: M,
    path: P,
    init?: TypedInitFor<P, M>,
  ): Promise<TypedResponse<P, M>> {
    const { path: pathParams, query, body, ...rest } = (init ?? {}) as ApiRequestOptions & {
      path?: Record<string, unknown>;
    };
    const res = await this.requestRaw<TypedResponse<P, M>>(fillPath(path, pathParams), {
      ...rest,
      method: method.toUpperCase() as NonNullable<ApiRequestOptions['method']>,
      body,
      query: query as ListQueryParams | undefined,
    });
    return res.data;
  }

  GET<P extends PathsFor<'get'>>(path: P, init?: TypedInitFor<P, 'get'>) {
    return this.typedCall('get', path, init);
  }
  POST<P extends PathsFor<'post'>>(path: P, init?: TypedInitFor<P, 'post'>) {
    return this.typedCall('post', path, init);
  }
  PUT<P extends PathsFor<'put'>>(path: P, init?: TypedInitFor<P, 'put'>) {
    return this.typedCall('put', path, init);
  }
  PATCH<P extends PathsFor<'patch'>>(path: P, init?: TypedInitFor<P, 'patch'>) {
    return this.typedCall('patch', path, init);
  }
  DELETE<P extends PathsFor<'delete'>>(path: P, init?: TypedInitFor<P, 'delete'>) {
    return this.typedCall('delete', path, init);
  }

  async exportCsv(path: string, query?: ListQueryParams): Promise<string> {
    const res = await this.requestRaw<string>(path, {
      method: 'GET',
      query,
      accept: 'text/csv',
    });
    return res.data;
  }

  /** Tải nội dung nhị phân/văn bản (vd. file xuất) về Blob kèm tên file từ Content-Disposition. */
  async downloadBlob(path: string, accept = '*/*'): Promise<{ blob: Blob; filename?: string }> {
    const url = this.resolveUrl(path);
    let response: Response;
    try {
      response = await this.fetchImpl(url, {
        method: 'GET',
        headers: { Accept: accept, 'Accept-Language': this.hooks.getLocale?.() ?? 'vi' },
        credentials: 'same-origin',
      });
    } catch (err) {
      const problem: ApiProblem = {
        type: 'about:blank',
        title: 'Network error',
        status: 0,
        code: ERROR_CODES.NETWORK_ERROR,
        request_id: '',
        detail: err instanceof Error ? err.message : 'Unable to reach server',
      };
      throw new ApiError({ status: 0, problem, isNetworkError: true });
    }
    if (!response.ok) {
      let problem: ApiProblem = {
        type: 'about:blank',
        title: response.statusText || 'Error',
        status: response.status,
        code: ERROR_CODES.INTERNAL,
        request_id: '',
      };
      try {
        problem = { ...problem, ...((await response.json()) as Partial<ApiProblem>) };
      } catch {
        // thân không phải JSON
      }
      if (response.status === 401) this.hooks.onUnauthenticated?.(new ApiError({ status: 401, problem }));
      throw new ApiError({ status: response.status, problem, requestId: response.headers.get('Request-Id') ?? undefined });
    }
    const cd = response.headers.get('Content-Disposition') ?? '';
    const m = /filename\*?=(?:UTF-8'')?"?([^";]+)"?/i.exec(cd);
    let filename: string | undefined;
    if (m?.[1]) {
      try {
        filename = decodeURIComponent(m[1]);
      } catch {
        filename = m[1];
      }
    }
    return { blob: await response.blob(), filename };
  }

  /**
   * Tải file lên (multipart/form-data) có tiến độ (R3). Phần thân nằm ở ./upload, nạp lười để không vào bundle tải đầu;
   * cùng quy ước với client có kiểu: CSRF, Idempotency-Key (tự sinh; truyền lại khi thử lại), lỗi problem+json thành
   * ApiError theo `code`, hook 401/xác thực lại (gửi lại cùng khoá)/429/503.
   */
  upload<T = unknown>(path: string, formData: FormData, options: UploadOptions = {}): Promise<T> {
    return import('./upload').then((m) =>
      m.runUpload<T>(
        {
          url: this.resolveUrl(path),
          csrf: this.csrfToken,
          hooks: this.hooks,
          xhr: this.xhrImpl,
          retry: (o) => this.upload<T>(path, formData, o),
        },
        formData,
        options,
      ),
    );
  }

  async pollOperation<T extends { status: string } = JobItem>(
    locationPath: string,
    options?: {
      onUpdate?: (item: T) => void;
      signal?: AbortSignal;
      delaysMs?: number[];
    },
  ): Promise<T> {
    const delays = options?.delaysMs ?? [1000, 2000, 4000, 10000];
    let attempt = 0;
    const terminal = new Set(['succeeded', 'failed', 'cancelled', 'expired', 'ready', 'committed']);
    while (true) {
      if (options?.signal?.aborted) {
        throw options.signal.reason ?? new DOMException('Aborted', 'AbortError');
      }
      const item = await this.get<T>(locationPath, undefined, {
        background: true,
        signal: options?.signal,
      });
      options?.onUpdate?.(item);
      if (terminal.has(item.status)) {
        return item;
      }
      const delay = delays[Math.min(attempt, delays.length - 1)] ?? 10000;
      attempt += 1;
      await sleep(delay, options?.signal);
    }
  }

  async reportClientError(payload: {
    message: string;
    stack?: string;
    url_path: string;
    app_version: string;
  }): Promise<void> {
    try {
      await this.requestRaw('/client-errors', {
        method: 'POST',
        body: payload,
        autoIdempotency: false,
        background: true,
        skipErrorHooks: true,
      });
    } catch {
      // Silently ignore client error reporting failures
    }
  }
}

export function createApiClient(options?: {
  baseUrl?: string;
  fetchImpl?: typeof fetch;
  hooks?: ApiClientHooks;
  xhrImpl?: () => XMLHttpRequest;
}): WebkitApiClient {
  return new WebkitApiClient(options);
}
