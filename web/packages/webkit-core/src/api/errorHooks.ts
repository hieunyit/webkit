// Phản ứng chung trước lỗi HTTP của client.ts và upload.ts; KHÔNG xuất ra API public của gói.
import { ERROR_CODES, type ApiError } from './errors';
import type { ApiClientHooks } from './client';
import { sleep } from './shared';

/** Giới hạn tự gửi lại sau 429: tối đa 2 lần, tổng thời gian chờ không quá 30 giây. */
export const RATE_LIMIT_MAX_RETRIES = 2;
export const RATE_LIMIT_MAX_TOTAL_WAIT_MS = 30_000;

export interface RetryState {
  skipErrorHooks?: boolean;
  skipReauthHook?: boolean;
  skipPrivacyHook?: boolean;
  retryOn429?: boolean;
  rateLimitState?: { attempts: number; waitedMs: number };
  signal?: AbortSignal;
}

/**
 * Gọi hook tương ứng với lỗi. Trả `{ value }` khi request đã được gửi lại bằng `retry` (sau xác thực lại, xác nhận thông
 * báo dữ liệu cá nhân, hoặc chờ 429); trả undefined thì nơi gọi ném `error`.
 */
export async function runErrorHooks<R>(
  hooks: ApiClientHooks,
  error: ApiError,
  state: RetryState,
  safeToRetry: boolean,
  retry: (patch: RetryState) => Promise<R>,
): Promise<{ value: R } | undefined> {
  if (state.skipErrorHooks) return undefined;
  const { status, code } = error;
  if (status === 401) {
    hooks.onUnauthenticated?.(error);
  } else if (status === 403 && code === ERROR_CODES.REAUTH_REQUIRED && !state.skipReauthHook && hooks.onReauthRequired) {
    if (await hooks.onReauthRequired(error)) return { value: await retry({ skipReauthHook: true }) };
  } else if (
    status === 403 &&
    code === ERROR_CODES.PRIVACY_NOTICE_REQUIRED &&
    !state.skipPrivacyHook &&
    hooks.onPrivacyNoticeRequired
  ) {
    if (await hooks.onPrivacyNoticeRequired(error)) return { value: await retry({ skipPrivacyHook: true }) };
  } else if (status === 429) {
    const waitSeconds = error.retryAfterSeconds ?? 1;
    const { attempts, waitedMs } = state.rateLimitState ?? { attempts: 0, waitedMs: 0 };
    const waitMs = Math.max(0, waitSeconds) * 1000;
    if (
      state.retryOn429 !== false &&
      safeToRetry &&
      attempts < RATE_LIMIT_MAX_RETRIES &&
      waitedMs + waitMs <= RATE_LIMIT_MAX_TOTAL_WAIT_MS
    ) {
      hooks.onRateLimitWait?.(waitSeconds, { attempt: attempts + 1, maxAttempts: RATE_LIMIT_MAX_RETRIES });
      await sleep(waitMs, state.signal);
      return { value: await retry({ rateLimitState: { attempts: attempts + 1, waitedMs: waitedMs + waitMs } }) };
    }
    hooks.onRateLimited?.(error, waitSeconds);
  } else if (status === 503 && error.problem.is_maintenance === true) {
    // Chỉ chế độ bảo trì mới che cả ứng dụng; 503 khác (quá tải, hết giờ truy vấn) là lỗi của riêng yêu cầu đó.
    hooks.onMaintenance?.(error);
  }
  return undefined;
}
