import { MutationCache } from '@tanstack/react-query';
import { isApiError } from '@hieunyit/webkit-core';

/** Thông điệp hiển thị cho người dùng từ một lỗi API (problem+json) hoặc lỗi thường. */
function errorMessage(error: unknown): string {
  if (isApiError(error)) return error.problem.detail || error.problem.title || error.code;
  return error instanceof Error ? error.message : String(error);
}

// Lỗi đã có lớp phủ riêng (đăng nhập lại, giới hạn tốc độ, bảo trì) thì không báo thêm.
const OVERLAY_STATUS = new Set([401, 429, 503]);

export type ErrorSink = { current: ((message: string) => void) | null };

/**
 * Cách xử lý lỗi mutation DUY NHẤT: toast `danger`. Mutation tự xử lý lỗi (có `onError`) hoặc
 * đặt `meta: { silent: true }` (lỗi hiện trong form) thì được bỏ qua.
 */
export function createMutationCache(sink: ErrorSink): MutationCache {
  return new MutationCache({
    onError: (error, _variables, _context, mutation) => {
      if (mutation.options.onError || mutation.meta?.silent) return;
      if (isApiError(error) && OVERLAY_STATUS.has(error.status)) return;
      sink.current?.(errorMessage(error));
    },
  });
}
