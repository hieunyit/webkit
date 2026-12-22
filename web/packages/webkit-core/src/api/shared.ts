// Hàm dùng chung của client.ts và upload.ts; KHÔNG xuất ra API public của gói.
import { ERROR_CODES } from './errors';
import type { ApiProblem } from './types';

/** URL có cùng origin với trang không (chỉ khi đó mới gắn Csrf-Token và cookie). */
export function isSamePageOrigin(url: string): boolean {
  const page = globalThis.location?.href;
  if (!page) return true;
  try {
    const pageUrl = new URL(page);
    return new URL(url, pageUrl).origin === pageUrl.origin;
  } catch {
    return false;
  }
}

/** Mã lỗi khi phản hồi không có problem+json (vd. proxy trả 413). */
export function fallbackErrorCode(status: number): ApiProblem['code'] {
  if (status === 413) return ERROR_CODES.PAYLOAD_TOO_LARGE;
  if (status === 415) return ERROR_CODES.UNSUPPORTED_MEDIA_TYPE;
  if (status === 429) return ERROR_CODES.RATE_LIMITED;
  if (status === 503) return ERROR_CODES.UNAVAILABLE;
  return ERROR_CODES.INTERNAL;
}

/** Ghép thân lỗi của server lên fallback; bỏ null/undefined để không xoá title/status/code/request_id mặc định. */
export function toProblem(body: unknown, fallback: ApiProblem): ApiProblem {
  if (!body || typeof body !== 'object' || Array.isArray(body)) return fallback;
  return { ...fallback, ...Object.fromEntries(Object.entries(body).filter(([, v]) => v !== null && v !== undefined)) };
}

export function sleep(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(signal.reason ?? new DOMException('Aborted', 'AbortError'));
      return;
    }
    const onAbort = () => {
      clearTimeout(timer);
      reject(signal?.reason ?? new DOMException('Aborted', 'AbortError'));
    };
    const timer = setTimeout(() => {
      signal?.removeEventListener('abort', onAbort);
      resolve();
    }, ms);
    signal?.addEventListener('abort', onAbort, { once: true });
  });
}
