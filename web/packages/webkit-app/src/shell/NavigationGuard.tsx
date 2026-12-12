import React, { Suspense, lazy, useRef } from 'react';
import { useBlocker } from '@tanstack/react-router';

// Hộp hỏi "Rời trang khi chưa lưu?" chỉ tải khi điều hướng thật sự bị chặn.
const UnsavedChangesDialog = lazy(() => import('./UnsavedChangesDialog'));

/**
 * Guard điều hướng cho form chưa lưu (cung cấp qua `NavigationGuardContext` ở route gốc).
 * `useBlocker` của TanStack Router chặn điều hướng nội bộ (link, navigate, nút quay lại) và cả beforeunload;
 * người dùng chọn "Ở lại" (reset) hoặc "Rời trang" (proceed) trong hộp thoại i18n.
 */
export function RouterNavigationGuard({ when }: { when: boolean }) {
  const whenRef = useRef(when);
  whenRef.current = when;
  const blocker = useBlocker({
    shouldBlockFn: () => whenRef.current,
    enableBeforeUnload: () => whenRef.current,
    withResolver: true,
  });
  if (blocker.status !== 'blocked') return null;
  return (
    <Suspense fallback={null}>
      <UnsavedChangesDialog onStay={blocker.reset} onLeave={blocker.proceed} />
    </Suspense>
  );
}
