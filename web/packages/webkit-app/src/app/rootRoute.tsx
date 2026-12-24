import React, { useEffect, useMemo } from 'react';
import { Outlet, createRootRoute, useNavigate } from '@tanstack/react-router';
import type { WebkitApiClient } from '@hieunyit/webkit-core';
import { NavigationGuardContext } from '@hieunyit/webkit-ui';
import { installGlobalErrorReporting, reportUncaught, useOnlineStatus } from '../lib/clientErrors';
import { OfflinePage, ServerErrorPage } from '../pages/errors/ErrorPages';
import { RouterNavigationGuard } from '../shell/NavigationGuard';

/** Where client error reports come from; `getPathname` is read when the error happens. */
export interface ErrorReportContext {
  api: WebkitApiClient;
  appVersion: string;
  getPathname: () => string;
}

export function createRootLayoutRoute({ api, appVersion, getPathname }: ErrorReportContext) {
  function RouteError({ error: rawError, reset }: { error: unknown; reset: () => void }) {
    const error = useMemo(() => (rawError instanceof Error ? rawError : new Error(String(rawError))), [rawError]);
    const navigate = useNavigate();
    useEffect(() => {
      reportUncaught(api, error, { appVersion, pathname: getPathname() });
    }, [error]);
    const requestId = (error as { requestId?: string }).requestId;
    return (
      <ServerErrorPage
        requestId={requestId}
        onRetry={reset}
        onGoHome={() => {
          reset();
          void navigate({ to: '/' });
        }}
      />
    );
  }

  const rootRoute = createRootRoute({
    component: function RootLayout() {
      const online = useOnlineStatus();
      useEffect(() => installGlobalErrorReporting(api, appVersion, getPathname), []);
      if (!online) return <OfflinePage onRetry={() => window.location.reload()} />;
      // Form chưa lưu (FormDialog/FormPage/UnsavedChangesGuard) chặn điều hướng nội bộ qua useBlocker.
      return (
        <NavigationGuardContext.Provider value={RouterNavigationGuard}>
          <Outlet />
        </NavigationGuardContext.Provider>
      );
    },
    errorComponent: RouteError,
  });

  return { rootRoute, RouteError };
}

export type RootRouteType = ReturnType<typeof createRootLayoutRoute>['rootRoute'];
