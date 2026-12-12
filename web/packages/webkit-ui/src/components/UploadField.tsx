import React, { lazy, Suspense } from 'react';

/** Hàm gửi một file; thường là `(file, o) => api.upload(path, formDataOf(file), o)` của @hieunyit/webkit-core. */
export type UploadFn<T> = (
  file: File,
  options: { onProgress: (p: { percent: number }) => void; signal: AbortSignal; idempotencyKey: string },
) => Promise<T>;

export interface UploadFieldProps<T> {
  label?: string;
  hint?: string;
  /** Thuộc tính accept của input (gợi ý cho hộp chọn file; server vẫn kiểm bằng magic bytes). */
  accept?: string;
  /** Kiểm ở trình duyệt trước khi gửi (server vẫn là nơi quyết định). */
  maxBytes?: number;
  multiple?: boolean;
  disabled?: boolean;
  upload: UploadFn<T>;
  onUploaded?: (result: T, file: File) => void;
  className?: string;
}

// Phần thân (kéo thả, tiến độ, huỷ, thử lại) nạp lười: không vào bundle tải đầu.
const Impl = lazy(() => import('./UploadFieldImpl'));

/**
 * Ô tải file (R3): kéo thả hoặc chọn file, thanh tiến độ, huỷ, thử lại (giữ Idempotency-Key), thông báo cho trình đọc
 * màn hình qua aria-live. Lỗi hiển thị theo mã problem+json (`errorText`).
 */
export function UploadField<T>(props: UploadFieldProps<T>) {
  return (
    <Suspense fallback={<div className="h-24 animate-pulse rounded-[var(--wk-r-2)] bg-[var(--wk-subtle)]" />}>
      <Impl {...(props as UploadFieldProps<unknown>)} />
    </Suspense>
  );
}

/** FormData với một file ở trường `field` (mặc định "file"), dùng cùng api.upload. */
export function formDataOf(file: File, field = 'file'): FormData {
  const fd = new FormData();
  fd.append(field, file, file.name);
  return fd;
}
