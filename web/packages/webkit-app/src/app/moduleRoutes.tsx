import React, { lazy } from 'react';
import { createRoute } from '@tanstack/react-router';
import { PluginSurface, type LazyComponentLoader, type PluginCrashInfo, type WebkitModule } from '@hieunyit/webkit-core';
import { reportUncaught } from '../lib/clientErrors';
import { sanitizeSearch } from '../lib/urlState';
import { ServerErrorPage } from '../pages/errors/ErrorPages';
import { PluginI18nGate, isPluginEnabled, useEnabledPlugins } from '../shell/plugins';
import { AppLoadingFallback, LazyPage } from './LazyPage';
import { ProtectedRouteGuard } from './ProtectedRouteGuard';
import type { ErrorReportContext } from './rootRoute';
import type { ShellRouteType } from './shellRoute';

const PluginDisabledPage = lazy(() => import('../pages/errors/PluginDisabledPage'));

/** Trang (route) của plugin ném lỗi: "Plugin X gặp lỗi" + request id + thử lại. */
const PluginCrashPage = ({ pluginId, requestId, retry }: PluginCrashInfo) => (
  <ServerErrorPage plugin={pluginId} requestId={requestId} onRetry={retry} />
);

export function createModuleRoutes({
  shellLayoutRoute,
  unauthTarget,
  modules,
  plugins,
  api,
  appVersion,
  getPathname,
}: ErrorReportContext & {
  shellLayoutRoute: ShellRouteType;
  unauthTarget: () => '/login' | '/session-expired';
  modules: WebkitModule[];
  plugins: WebkitModule[];
}) {
  /**
   * Trang của module/plugin: ranh giới lỗi riêng ("Plugin X gặp lỗi" + request id + thử lại, không trắng trang).
   * Plugin đang tắt (theo /meta.enabled_plugins) hiện "Tính năng đang tắt"; /meta chưa tải xong thì chờ.
   */
  function ModulePage({ moduleId, loader, plugin }: { moduleId: string; loader: LazyComponentLoader<any>; plugin: boolean }) {
    const enabled = isPluginEnabled(useEnabledPlugins(), moduleId);
    if (plugin && !enabled)
      return (
        <LazyPage bundle="plugins">
          {enabled === undefined ? <AppLoadingFallback /> : <PluginDisabledPage plugin={moduleId} />}
        </LazyPage>
      );
    return (
      <LazyPage>
        <PluginI18nGate pluginId={moduleId}>
          <PluginSurface
            pluginId={moduleId}
            loader={loader}
            fallback={<AppLoadingFallback />}
            onError={(err) => reportUncaught(api, err, { appVersion, pathname: getPathname() })}
            crash={PluginCrashPage}
          />
        </PluginI18nGate>
      </LazyPage>
    );
  }

  // Module/plugin routes: plugin tắt vẫn đăng ký route (để báo "đang tắt" thay vì 404), lọc ở ModulePage.
  return [
    ...modules.map((mod) => [mod, false] as const),
    ...plugins.map((mod) => [mod, true] as const),
  ].flatMap(([mod, plugin]) =>
    mod.routes.map((routeDef) =>
      createRoute({
        getParentRoute: () => shellLayoutRoute,
        validateSearch: sanitizeSearch,
        path: routeDef.path,
        // `public: true` = mọi người dùng đã đăng nhập (modules/types.ts), nên vẫn qua guard để kiểm phiên.
        component: () => (
          <ProtectedRouteGuard permission={routeDef.public ? undefined : routeDef.permission} unauthTarget={unauthTarget}>
            <ModulePage moduleId={mod.id} loader={routeDef.page} plugin={plugin} />
          </ProtectedRouteGuard>
        ),
      }),
    ),
  );
}
