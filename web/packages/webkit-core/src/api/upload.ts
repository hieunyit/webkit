// Phần thân của WebkitApiClient.upload (R3), tách riêng để nạp lười: XHR vì fetch chưa báo tiến độ gửi.
import { ApiError, ERROR_CODES, parseRetryAfter } from './errors';
import type { ApiClientHooks, UploadOptions } from './client';
import { RATE_LIMIT_MAX_RETRIES, RATE_LIMIT_MAX_TOTAL_WAIT_MS, generateIdempotencyKey } from './client';
import { fallbackErrorCode, isSamePageOrigin, sleep } from './shared';
import type { ApiProblem } from './types';

interface UploadContext {
  url: string;
  csrf: string | null;
  hooks: ApiClientHooks;
  xhr: () => XMLHttpRequest;
  /** Gửi lại toàn bộ (sau khi xác thực lại / 429 / privacy), cùng Idempotency-Key. */
  retry: (options: UploadOptions) => Promise<unknown>;
}

interface Raw {
  status: number;
  body: string;
  contentType: string;
  requestId?: string;
  retryAfter: string | null;
}

function networkError(title = 'Network error', detail?: string): ApiError {
  return new ApiError({
    status: 0,
    isNetworkError: true,
    problem: { type: 'about:blank', title, status: 0, code: ERROR_CODES.NETWORK_ERROR, request_id: '', detail },
  });
}

export async function runUpload<T>(ctx: UploadContext, formData: FormData, options: UploadOptions): Promise<T> {
  const idempotencyKey = options.idempotencyKey ?? generateIdempotencyKey();
  const { signal } = options;
  if (signal?.aborted) throw signal.reason ?? new DOMException('Aborted', 'AbortError');
  const sameOrigin = isSamePageOrigin(ctx.url);
  const result = await new Promise<Raw>((resolve, reject) => {
    const xhr = ctx.xhr();
    xhr.open(options.method ?? 'POST', ctx.url, true);
    xhr.withCredentials = sameOrigin;
    if (options.timeoutMs && options.timeoutMs > 0) xhr.timeout = options.timeoutMs;
    xhr.setRequestHeader('Accept', 'application/json');
    xhr.setRequestHeader('Accept-Language', ctx.hooks.getLocale?.() ?? 'vi');
    xhr.setRequestHeader('Idempotency-Key', idempotencyKey);
    if (ctx.csrf && sameOrigin) xhr.setRequestHeader('Csrf-Token', ctx.csrf);
    const onAbort = () => xhr.abort();
    signal?.addEventListener('abort', onAbort, { once: true });
    const done = () => signal?.removeEventListener('abort', onAbort);
    if (options.onProgress && xhr.upload) {
      xhr.upload.onprogress = (ev: ProgressEvent) => {
        const total = ev.lengthComputable ? ev.total : 0;
        options.onProgress?.({ loaded: ev.loaded, total, percent: total ? Math.min(100, Math.round((ev.loaded / total) * 100)) : 0 });
      };
    }
    xhr.onload = () => {
      done();
      resolve({
        status: xhr.status,
        body: typeof xhr.responseText === 'string' ? xhr.responseText : '',
        contentType: xhr.getResponseHeader('Content-Type') ?? '',
        requestId: xhr.getResponseHeader('Request-Id') ?? undefined,
        retryAfter: xhr.getResponseHeader('Retry-After'),
      });
    };
    xhr.onerror = () => {
      done();
      reject(networkError());
    };
    xhr.ontimeout = () => {
      done();
      reject(networkError('Request timeout', 'Upload timed out'));
    };
    xhr.onabort = () => {
      done();
      reject(signal?.reason ?? new DOMException('Aborted', 'AbortError'));
    };
    xhr.send(formData);
  });
  if (result.status === 0) {
    throw networkError();
  }
  const ct = result.contentType.toLowerCase();
  if (result.status >= 200 && result.status < 300) {
    if (!result.body) return undefined as T;
    if (ct.includes('json')) return JSON.parse(result.body) as T; // JSON hỏng thì ném lỗi như client fetch
    return result.body as unknown as T;
  }
  let problem: ApiProblem = {
    type: 'about:blank',
    title: 'Error',
    status: result.status,
    code: fallbackErrorCode(result.status),
    request_id: result.requestId ?? '',
  };
  if (ct.includes('json')) {
    try {
      const parsed = JSON.parse(result.body) as unknown;
      if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
        const p = parsed as Partial<ApiProblem>;
        problem = { ...problem, ...p, code: p.code ?? problem.code, request_id: p.request_id ?? problem.request_id };
      }
    } catch {
      // thân không phải JSON
    }
  }
  const retryAfterSeconds = parseRetryAfter(result.retryAfter);
  const err = new ApiError({
    status: result.status,
    problem,
    requestId: problem.request_id || result.requestId,
    retryAfterSeconds,
  });
  const hooks = ctx.hooks;
  if (!options.skipErrorHooks) {
    if (result.status === 401) {
      hooks.onUnauthenticated?.(err);
    } else if (
      result.status === 403 &&
      problem.code === ERROR_CODES.REAUTH_REQUIRED &&
      !options.skipReauthHook &&
      hooks.onReauthRequired
    ) {
      if (await hooks.onReauthRequired(err)) {
        return (await ctx.retry({ ...options, idempotencyKey, skipReauthHook: true })) as T;
      }
    } else if (
      result.status === 403 &&
      problem.code === ERROR_CODES.PRIVACY_NOTICE_REQUIRED &&
      !options.skipPrivacyHook &&
      hooks.onPrivacyNoticeRequired
    ) {
      if (await hooks.onPrivacyNoticeRequired(err)) {
        return (await ctx.retry({ ...options, idempotencyKey, skipPrivacyHook: true })) as T;
      }
    } else if (result.status === 429) {
      const waitSeconds = retryAfterSeconds ?? 1;
      const state = options.rateLimitState ?? { attempts: 0, waitedMs: 0 };
      const waitMs = Math.max(0, waitSeconds) * 1000;
      if (
        options.retryOn429 !== false &&
        state.attempts < RATE_LIMIT_MAX_RETRIES &&
        state.waitedMs + waitMs <= RATE_LIMIT_MAX_TOTAL_WAIT_MS
      ) {
        hooks.onRateLimitWait?.(waitSeconds, {
          attempt: state.attempts + 1,
          maxAttempts: RATE_LIMIT_MAX_RETRIES,
        });
        await sleep(waitMs, signal);
        return (await ctx.retry({
          ...options,
          idempotencyKey,
          rateLimitState: { attempts: state.attempts + 1, waitedMs: state.waitedMs + waitMs },
        })) as T;
      }
      hooks.onRateLimited?.(err, waitSeconds);
    } else if (result.status === 503 && err.problem.is_maintenance === true) {
      hooks.onMaintenance?.(err);
    }
  }
  throw err;
}
