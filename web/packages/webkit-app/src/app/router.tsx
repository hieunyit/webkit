import { createBrowserHistory, createRouter, type RouterHistory } from '@tanstack/react-router';
import type { ModuleI18nResource, WebkitApiClient, WebkitModule } from '@hieunyit/webkit-core';
import { createModuleRoutes } from './moduleRoutes';
import { createPublicRoutes } from './publicRoutes';
import { createRootLayoutRoute, type ErrorReportContext } from './rootRoute';
import type { SessionState } from './sessionState';
import { createShellPageRoutes } from './shellPageRoutes';
import { createShellRoute } from './shellRoute';

export function createAppRouter({
  api,
  appVersion,
  history,
  modules,
  plugins,
  moduleI18n,
  session,
}: {
  api: WebkitApiClient;
  appVersion: string;
  history: RouterHistory | undefined;
  modules: WebkitModule[];
  plugins: WebkitModule[];
  moduleI18n: ModuleI18nResource;
  session: SessionState;
}) {
  const errorContext: ErrorReportContext = { api, appVersion, getPathname: () => router.state.location.pathname };
  const { unauthTarget } = session;
  const { rootRoute, RouteError } = createRootLayoutRoute(errorContext);
  const shellLayoutRoute = createShellRoute(rootRoute, session, moduleI18n);
  const { pageRoutes, notFoundRoute } = createShellPageRoutes(shellLayoutRoute, unauthTarget);

  const routeTree = rootRoute.addChildren([
    ...createPublicRoutes(rootRoute),
    shellLayoutRoute.addChildren([
      ...pageRoutes,
      ...createModuleRoutes({ shellLayoutRoute, unauthTarget, modules, plugins, ...errorContext }),
      notFoundRoute,
    ]),
  ]);

  const router = createRouter({
    routeTree,
    defaultErrorComponent: RouteError,
    history: history ?? (typeof window !== 'undefined' ? createBrowserHistory() : undefined),
  });

  return router;
}
