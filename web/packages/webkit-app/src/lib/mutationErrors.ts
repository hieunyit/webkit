import { MutationCache } from '@tanstack/react-query';
import { describeError, isApiError, type ApiError, type ErrorTranslate } from '@hieunyit/webkit-core';

// Lỗi đã có lớp phủ riêng (đăng nhập lại, giới hạn tốc độ, bảo trì) thì không báo thêm.
const hasOverlay = (e: ApiError) => e.status === 401 || e.status === 429 || (e.status === 503 && e.problem.is_maintenance === true);

/** Nơi nhận lỗi: `message` đã dịch theo `code`; `detail` (tiếng Anh của server) chỉ để hiện phụ. */
export type ErrorSink = { current: ((message: string, detail?: string) => void) | null };

/**
 * Cách xử lý lỗi mutation DUY NHẤT: toast `danger` với thông điệp dịch từ `code` (O2: API chỉ trả tiếng Anh, không
 * hiện `detail` làm thông điệp chính). 412 dùng thông điệp xung đột chuẩn qua `conflictMessage`. Mutation tự xử lý lỗi
 * (có `onError`) hoặc đặt `meta: { silent: true }` (lỗi hiện trong form) thì được bỏ qua.
 */
export function createMutationCache(
  sink: ErrorSink,
  opts: { conflictMessage?: () => string; translate?: ErrorTranslate } = {},
): MutationCache {
  return new MutationCache({
    onError: (error, _variables, _context, mutation) => {
      if (mutation.options.onError || mutation.meta?.silent) return;
      if (isApiError(error) && hasOverlay(error)) return;
      // UI-07: 412 (If-Match cũ) ở thao tác không có form (xoá, bật/tắt...): thông điệp xung đột chuẩn, i18n.
      // Form sửa dùng useConflict412 (hộp so sánh) nên đã tự xử lý và không tới đây.
      if (isApiError(error) && error.status === 412 && opts.conflictMessage) {
        sink.current?.(opts.conflictMessage());
        return;
      }
      const d = describeError(error, opts.translate);
      sink.current?.(d.message, d.detail);
    },
  });
}
