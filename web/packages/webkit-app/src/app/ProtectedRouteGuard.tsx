import React, { lazy, useEffect } from 'react';
import { useNavigate, useRouter } from '@tanstack/react-router';
import { isApiError, useAuth, useHasAnyPermission, usePermission, usePermissions } from '@hieunyit/webkit-core';
import type { LazyBundleName } from '../i18n/lazyBundles';
import { ForbiddenPage, OfflinePage, ServerErrorPage } from '../pages/errors/ErrorPages';
import { AppLoadingFallback, LazyPage } from './LazyPage';

export const MaintenancePage = lazy(() => import('../pages/errors/RareErrorPages').then((m) => ({ default: m.MaintenancePage })));

export function ProtectedRouteGuard({
  permission,
  anyPermission,
  bundle,
  unauthTarget,
  children,
}: {
  permission?: string;
  /** Có BẤT KỲ quyền nào trong danh sách là vào được (dùng chung danh sách với sidebar). */
  anyPermission?: readonly string[];
  bundle?: LazyBundleName;
  /** Trang dành cho người chưa có phiên: /login, hoặc /session-expired nếu phiên vừa hết giữa chừng. */
  unauthTarget: () => '/login' | '/session-expired';
  children: React.ReactNode;
}) {
  const { status, scope, sessionError, refreshSession } = useAuth();
  const { isError: permissionsFailed, refreshPermissions } = usePermissions();
  const router = useRouter();
  const single = usePermission(permission, scope);
  const anyAllowed = useHasAnyPermission(anyPermission ? [...anyPermission] : [], scope);
  const allowed = anyPermission ? anyAllowed : single.allowed;
  const isLoading = single.isLoading;
  const navigate = useNavigate();

  useEffect(() => {
    if (status === 'unauthenticated') {
      // Hook 401 có thể đã điều hướng trước: không ghi đè return_to bằng chính trang đăng nhập.
      const { pathname, search } = router.state.location;
      if (pathname.startsWith('/login') || pathname === '/session-expired') return;
      void navigate({
        to: unauthTarget(),
        search: { return_to: `${pathname}${router.options.stringifySearch(search)}` } as any,
      });
    } else if (status === 'pending_mfa') {
      void navigate({ to: '/login/mfa' });
    } else if (status === 'mfa_enrollment_required') {
      void navigate({ to: '/login/enroll' });
    } else if (status === 'pending_link') {
      void navigate({ to: '/login/link' });
    }
  }, [status, navigate, router, unauthTarget]);

  if (status === 'loading' && sessionError) {
    return <SessionLoadError error={sessionError} onRetry={() => void refreshSession()} />;
  }

  if (status === 'loading' || (status === 'active' && isLoading && (permission || anyPermission))) {
    return <AppLoadingFallback />;
  }

  if (status !== 'active') {
    return <AppLoadingFallback />;
  }

  if ((permission || anyPermission) && !allowed && permissionsFailed) {
    // Chưa tải được quyền thì chưa biết có thiếu quyền hay không: không hiện 403.
    return (
      <ServerErrorPage
        onRetry={() => {
          void refreshPermissions(null);
          if (scope) void refreshPermissions(scope);
        }}
      />
    );
  }

  if ((permission || anyPermission) && !allowed) {
    return (
      <ForbiddenPage
        requiredPermission={permission ?? anyPermission!.join(' | ')}
        scope={scope}
        onGoHome={() => void navigate({ to: '/' })}
      />
    );
  }

  return <LazyPage bundle={bundle}>{children}</LazyPage>;
}

/** Lúc mở app mà GET phiên lỗi tạm thời: báo đúng loại lỗi và cho thử lại, không coi là đã đăng xuất. */
function SessionLoadError({ error, onRetry }: { error: Error; onRetry: () => void }) {
  if (isApiError(error) && error.isNetworkError) return <OfflinePage onRetry={onRetry} />;
  if (isApiError(error) && error.status === 503) {
    return (
      <LazyPage>
        <MaintenancePage onRetry={onRetry} />
      </LazyPage>
    );
  }
  return <ServerErrorPage requestId={isApiError(error) ? error.requestId : undefined} onRetry={onRetry} />;
}
