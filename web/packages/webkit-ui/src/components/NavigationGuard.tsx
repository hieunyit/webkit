import React, { createContext, useContext, useEffect } from 'react';

// Cảnh báo rời trang khi form chưa lưu: beforeunload + chặn điều hướng nội bộ (router).
// File riêng, không phụ thuộc react-hook-form/zod: shell (createApp) import context này mà không kéo mã form
// vào bundle ban đầu.

export function useUnsavedChangesWarning(isDirty: boolean): void {
  useEffect(() => {
    if (!isDirty || typeof window === 'undefined') return;
    const handler = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = '';
    };
    window.addEventListener('beforeunload', handler);
    return () => window.removeEventListener('beforeunload', handler);
  }, [isDirty]);
}

/**
 * Thành phần chặn điều hướng nội bộ do app cung cấp (webkit-app dùng `useBlocker` của TanStack Router và
 * hỏi xác nhận bằng hộp thoại i18n). webkit-ui không phụ thuộc router nên nhận qua context.
 */
export type NavigationGuardComponent = React.ComponentType<{ when: boolean }>;

export const NavigationGuardContext = createContext<NavigationGuardComponent | null>(null);

/**
 * Chặn rời trang khi `when` = true: điều hướng trong app (link, nút quay lại) hỏi xác nhận qua guard của app;
 * tải lại/đóng tab dùng `beforeunload`. Không có guard (vd. test không có router) thì chỉ còn `beforeunload`.
 * `FormDialog`/`FormPage` tự gắn; form tự viết dùng trực tiếp `<UnsavedChangesGuard when={isDirty} />`.
 */
export function UnsavedChangesGuard({ when }: { when: boolean }) {
  const Guard = useContext(NavigationGuardContext);
  useUnsavedChangesWarning(when && !Guard);
  return Guard ? <Guard when={when} /> : null;
}
