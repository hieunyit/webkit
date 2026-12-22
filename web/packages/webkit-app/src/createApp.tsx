import React, { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query';
import {
  Outlet,
  RouterProvider,
  createBrowserHistory,
  createRootRoute,
  createRoute,
  createRouter,
  redirect,
  useNavigate,
  useRouter,
  type RouterHistory,
} from '@tanstack/react-router';
import { I18nextProvider, useTranslation } from 'react-i18next';
import {
  AuthProvider,
  PreferencesSync,
  PermissionProvider,
  PluginScopeContext,
  PluginSurface,
  SlotProvider,
  ThemeProvider,
  createApiClient,
  createWebkitI18n,
  createModuleI18nResource,
  isHexColor,
  meetsWCAGAA,
  type ModuleI18nResource,
  useAuth,
  useHasAnyPermission,
  isApiError,
  usePermission,
  usePermissions,
  validateModules,
  type MetaSeed,
  type PreferencesSeed,
  type BrandConfig,
  type PrivacyNotice,
  type SessionSeed,
  type SupportedLocale,
  type UserSeed,
  type WebkitApiClient,
  type LazyComponentLoader,
  type PluginCrashInfo,
  type WebkitModule,
} from '@hieunyit/webkit-core';
import { NavigationGuardContext, ToastProvider, useToast } from '@hieunyit/webkit-ui';
import { RouterNavigationGuard } from './shell/NavigationGuard';
import { createMutationCache, type ErrorSink } from './lib/mutationErrors';
import { RequireBundle, type LazyBundleName } from './i18n/lazyBundles';
import { ADMIN_ACCESS } from './shell/adminAccess';
import {
  PluginI18nGate,
  PluginRuntimeContext,
  isPluginEnabled,
  useActiveModules,
  useEnabledPlugins,
  type PluginRuntime,
} from './shell/plugins';
import { createPluginQueryScope } from './shell/pluginQuery';
import { AppShell, type AppShellOverlays } from './shell/AppShell';
import { pushResolver, settleAll, type Resolver } from './lib/resolverQueue';
import { safeInternalPath } from './lib/safePath';
import { sanitizeSearch, useScopeUrlSync } from './lib/urlState';
import { installGlobalErrorReporting, reportUncaught, useOnlineStatus } from './lib/clientErrors';
import {
  ForbiddenPage,
  NotFoundPage,
  OfflinePage,
  ServerErrorPage,
} from './pages/errors/ErrorPages';

// Lazy-loaded standard pages (every page MUST be lazy-loaded)
const LoginPage = lazy(() => import('./pages/auth/LoginPage'));
const MfaPage = lazy(() => import('./pages/auth/MfaPage'));
const EnrollMfaPage = lazy(() => import('./pages/auth/EnrollMfaPage'));
const ForgotPasswordPage = lazy(() =>
  import('./pages/auth/AuthFlowsPages').then((m) => ({ default: m.ForgotPasswordPage })),
);
const ResetPasswordPage = lazy(() =>
  import('./pages/auth/AuthFlowsPages').then((m) => ({ default: m.ResetPasswordPage })),
);
const AcceptInvitePage = lazy(() =>
  import('./pages/auth/AuthFlowsPages').then((m) => ({ default: m.AcceptInvitePage })),
);
const ConfirmEmailPage = lazy(() =>
  import('./pages/auth/AuthFlowsPages').then((m) => ({ default: m.ConfirmEmailPage })),
);
const ReactivatePage = lazy(() =>
  import('./pages/auth/AuthFlowsPages').then((m) => ({ default: m.ReactivatePage })),
);
const ConfirmSsoLinkPage = lazy(() =>
  import('./pages/auth/AuthFlowsPages').then((m) => ({ default: m.ConfirmSsoLinkPage })),
);

const HomePage = lazy(() => import('./pages/HomePage'));
const InboxPage = lazy(() => import('./pages/InboxPage'));
const PersonalSettingsPage = lazy(() => import('./pages/settings/PersonalSettingsPage'));
const AdminIamPage = lazy(() => import('./pages/admin/AdminIamPage'));
const AdminRbacPage = lazy(() => import('./pages/admin/AdminRbacPage'));
const AdminSecurityPage = lazy(() => import('./pages/admin/AdminSecurityPage'));
const AdminSystemPage = lazy(() => import('./pages/admin/AdminSystemPage'));
const MaintenancePage = lazy(() => import('./pages/errors/RareErrorPages').then((m) => ({ default: m.MaintenancePage })));
const SessionExpiredPage = lazy(() =>
  import('./pages/errors/RareErrorPages').then((m) => ({ default: m.SessionExpiredPage })),
);
const PluginDisabledPage = lazy(() => import('./pages/errors/PluginDisabledPage'));

/** Tiny route fallback kept in the shell chunk; detailed table skeletons load with their destination page. */
function AppLoadingFallback() {
  const { t } = useTranslation('core');
  return (
    <div
      role="status"
      aria-busy="true"
      aria-label={t('app.loading')}
      data-testid="wk-loading-state"
      className="flex min-h-[240px] items-center justify-center gap-3 text-[length:var(--wk-text-sm)] text-[var(--wk-muted-fg)]"
    >
      <span
        aria-hidden="true"
        className="h-5 w-5 animate-spin rounded-full border-2 border-[var(--wk-primary)] border-r-transparent"
      />
      <span>{t('app.loading')}</span>
    </div>
  );
}

export interface CreateAppOptions {
  /** Module luôn bật. */
  modules: WebkitModule[];
  /**
   * Plugin (thường từ `plugins_gen.ts`): route, menu, slot, tìm kiếm và i18n chỉ hoạt động khi id nằm trong
   * `/meta.enabled_plugins`. Route của plugin đang tắt hiện trang "Tính năng đang tắt".
   */
  plugins?: WebkitModule[];
  brand: BrandConfig;
  apiBaseUrl?: string;
  apiClient?: WebkitApiClient;
  defaultLocale?: SupportedLocale;
  /** Phiên bản ứng dụng gửi kèm báo lỗi client (mặc định 'dev'). */
  appVersion?: string;
  history?: RouterHistory;
  initialAuth?: {
    session?: SessionSeed | null;
    user?: UserSeed | null;
    meta?: MetaSeed | null;
    /** Tuỳ chọn người dùng có sẵn (SSR/test), vd. `table_layouts`. */
    preferences?: PreferencesSeed | null;
    permissions?: string[];
    skipInitialFetch?: boolean;
  };
}

/** Suspends until every module i18n bundle is registered (X7). */
function ModuleI18nGate({ resource, children }: { resource: ModuleI18nResource; children: React.ReactNode }) {
  resource.read();
  return <>{children}</>;
}

function LazyPage({ children, bundle }: { children: React.ReactNode; bundle?: LazyBundleName }) {
  return (
    <Suspense fallback={<AppLoadingFallback />}>
      {bundle ? <RequireBundle name={bundle}>{children}</RequireBundle> : children}
    </Suspense>
  );
}

function ProtectedRouteGuard({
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

/** Nối lỗi mutation (QueryClient) với toast: gắn sink khi mount, gỡ khi unmount. */
function MutationErrorToasts({
  sink,
  waitSink,
}: {
  sink: ErrorSink;
  waitSink: { current: ((seconds: number) => void) | null };
}) {
  const { toast } = useToast();
  const { t } = useTranslation('core');
  useEffect(() => {
    // O2: tiêu đề là thông điệp đã dịch theo code; detail tiếng Anh của server chỉ là dòng phụ.
    sink.current = (title, detail) => toast({ title, ...(detail ? { description: detail } : {}), tone: 'danger' });
    // 429 tự chờ rồi gửi lại: báo "Đang chờ…" trong lúc chờ Retry-After.
    waitSink.current = (seconds) => toast({ title: t('rateLimit.waiting', { seconds }), tone: 'warning', duration: seconds * 1000 });
    return () => {
      sink.current = null;
      waitSink.current = null;
    };
  }, [sink, waitSink, toast, t]);
  return null;
}

/** Trang (route) của plugin ném lỗi: "Plugin X gặp lỗi" + request id + thử lại. */
const PluginCrashPage = ({ pluginId, requestId, retry }: PluginCrashInfo) => (
  <ServerErrorPage plugin={pluginId} requestId={requestId} onRetry={retry} />
);

/** Slot chỉ gồm module đang hoạt động (plugin tắt thì widget của nó biến mất ngay khi /meta đổi). */
function ActiveSlotProvider({ children }: { children: React.ReactNode }) {
  return <SlotProvider modules={useActiveModules()}>{children}</SlotProvider>;
}

export function createApp(options: CreateAppOptions) {
  const plugins = options.plugins ?? [];
  validateModules([...options.modules, ...plugins]);

  const api = options.apiClient ?? createApiClient({ baseUrl: options.apiBaseUrl ?? '/api/v1' });
  const i18n = createWebkitI18n(options.defaultLocale ?? 'vi');
  // zod chỉ cần khi có form: nạp lười để khỏi nằm trong bundle ban đầu.
  void import('./i18n/zodVi').then((m) => m.installZodErrorMap(() => i18n.language || 'vi'));
  const errorSink: ErrorSink = { current: null };
  const rateWaitSink: { current: ((seconds: number) => void) | null } = { current: null };
  const createQueryClient = () =>
    new QueryClient({
      mutationCache: createMutationCache(errorSink, {
        conflictMessage: () => i18n.t('errors.conflict412Toast', { ns: 'core' }),
        translate: (key, opts) => String(i18n.t(key, { ns: 'core', ...opts } as never)),
      }),
      defaultOptions: {
        queries: {
          retry: false,
          refetchOnWindowFocus: false,
          // Reuse freshly loaded page data during quick tab/route changes. Mutations still invalidate their keys;
          // queries with an explicit staleTime keep their own freshness policy.
          staleTime: 5_000,
        },
      },
    });
  const queryClient = createQueryClient();
  const pluginQuery = createPluginQueryScope(plugins.map((p) => p.id), createQueryClient);

  // X7: module i18n starts loading now; the shell renders behind <ModuleI18nGate> (Suspense) so no raw keys flash.
  const moduleI18n = createModuleI18nResource(i18n, options.modules);

  const pluginRuntime: PluginRuntime = {
    modules: options.modules,
    plugins,
    assumeAll: options.initialAuth?.skipInitialFetch,
    i18n: { instance: i18n, loaded: new Map() },
  };

  let setOverlayState: ((updater: (prev: InternalOverlayState) => InternalOverlayState) => void) | null = null;

  interface InternalOverlayState {
    maintenanceMessage: string | null;
    rateLimitSeconds: number | null;
    reauthResolvers: Resolver[];
    privacyNotice: PrivacyNotice | null;
    privacyResolvers: Resolver[];
  }

  const appVersion = options.appVersion ?? 'dev';

  function RouteError({ error: rawError, reset }: { error: unknown; reset: () => void }) {
    const error = useMemo(() => (rawError instanceof Error ? rawError : new Error(String(rawError))), [rawError]);
    const navigate = useNavigate();
    useEffect(() => {
      reportUncaught(api, error, { appVersion, pathname: router.state.location.pathname });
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
      useEffect(() => installGlobalErrorReporting(api, appVersion, () => router.state.location.pathname), []);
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

  // Public auth routes (outside AppShell)
  const loginRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/login',
    component: () => (
      <LazyPage>
        <LoginPage />
      </LazyPage>
    ),
  });
  const mfaRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/login/mfa',
    component: () => (
      <LazyPage>
        <MfaPage />
      </LazyPage>
    ),
  });
  const enrollRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/login/enroll',
    component: () => (
      <LazyPage>
        <EnrollMfaPage />
      </LazyPage>
    ),
  });
  const linkRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/login/link',
    component: () => (
      <LazyPage>
        <ConfirmSsoLinkPage />
      </LazyPage>
    ),
  });
  const forgotRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/forgot',
    component: () => (
      <LazyPage>
        <ForgotPasswordPage />
      </LazyPage>
    ),
  });
  const resetRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/reset/$token',
    component: () => (
      <LazyPage>
        <ResetPasswordPage />
      </LazyPage>
    ),
  });
  const inviteRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/invite/$token',
    component: () => (
      <LazyPage>
        <AcceptInvitePage />
      </LazyPage>
    ),
  });
  const reactivateRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/reactivate/$token',
    component: () => (
      <LazyPage>
        <ReactivatePage />
      </LazyPage>
    ),
  });
  const sessionExpiredRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/session-expired',
    validateSearch: sanitizeSearch,
    component: function SessionExpiredRoute() {
      const navigate = useNavigate();
      return (
        <main className="flex min-h-screen items-center justify-center bg-[var(--wk-bg)] p-4">
          <LazyPage>
            <SessionExpiredPage
              onSignIn={() => {
                const returnTo = safeInternalPath(new URLSearchParams(window.location.search).get('return_to'));
                void navigate({ to: '/login', search: { return_to: returnTo } as any });
              }}
            />
          </LazyPage>
        </main>
      );
    },
  });
  const emailRoute = createRoute({
    getParentRoute: () => rootRoute,
    path: '/email/$token',
    component: () => (
      <LazyPage>
        <ConfirmEmailPage />
      </LazyPage>
    ),
  });

  // Phiên từng hoạt động rồi bị 401 giữa chừng => trang "phiên hết hạn" thay vì đẩy thẳng về /login.
  let sessionWasActive = false;
  let rateLimitTimer: ReturnType<typeof setTimeout> | null = null;
  let privacyFetch: Promise<PrivacyNotice> | null = null;
  let activePrivacyNotice: PrivacyNotice | null = null;
  const clearAuthRef: { current: (() => void) | null } = { current: null };
  const unauthTarget = () => (sessionWasActive ? ('/session-expired' as const) : ('/login' as const));
  // Shell layout route
  const shellLayoutRoute = createRoute({
    getParentRoute: () => rootRoute,
    id: '_shell',
    component: function ShellLayout() {
      const { api: ctxApi, reauthenticate, status: authStatus } = useAuth();
      const activeModules = useActiveModules();
      useScopeUrlSync();
      useEffect(() => {
        if (authStatus === 'active') sessionWasActive = true;
      }, [authStatus]);
      const [overlay, setOverlay] = useState<InternalOverlayState>({
        maintenanceMessage: null,
        rateLimitSeconds: null,
        reauthResolvers: [],
        privacyNotice: null,
        privacyResolvers: [],
      });
      const overlaySetterRef = useRef(setOverlay);
      overlaySetterRef.current = setOverlay;
      const overlayRef = useRef(overlay);
      overlayRef.current = overlay;

      useEffect(() => {
        setOverlayState = (updater) => overlaySetterRef.current(updater);
        return () => {
          setOverlayState = null;
          if (rateLimitTimer !== null) {
            clearTimeout(rateLimitTimer);
            rateLimitTimer = null;
          }
          activePrivacyNotice = null;
          settleAll(overlayRef.current.reauthResolvers, false);
          settleAll(overlayRef.current.privacyResolvers, false);
        };
      }, []);

      if (overlay.maintenanceMessage !== null) {
        return (
          <LazyPage>
            <MaintenancePage
              message={overlay.maintenanceMessage || undefined}
              onRetry={() => setOverlay((prev) => ({ ...prev, maintenanceMessage: null }))}
            />
          </LazyPage>
        );
      }

      const overlays: AppShellOverlays = {
        reauthOpen: overlay.reauthResolvers.length > 0,
        onReauthSubmit: async (code: string) => {
          await reauthenticate(code);
          setOverlay((prev) => ({ ...prev, reauthResolvers: settleAll(prev.reauthResolvers, true) }));
        },
        onReauthCancel: () => {
          setOverlay((prev) => ({ ...prev, reauthResolvers: settleAll(prev.reauthResolvers, false) }));
        },
        privacyNotice: overlay.privacyNotice,
        onPrivacyAcknowledge: async () => {
          if (overlay.privacyNotice) {
            await ctxApi.post('/me/privacy-notice:acknowledge', {
              version: overlay.privacyNotice.version,
            });
          }
          activePrivacyNotice = null;
          setOverlay((prev) => ({ ...prev, privacyNotice: null, privacyResolvers: settleAll(prev.privacyResolvers, true) }));
        },
        rateLimitSeconds: overlay.rateLimitSeconds,
      };

      return (
        <Suspense fallback={<AppLoadingFallback />}>
          <ModuleI18nGate resource={moduleI18n}>
            <AppShell modules={activeModules} overlays={overlays}>
              <Outlet />
            </AppShell>
          </ModuleI18nGate>
        </Suspense>
      );
    },
  });

  const homeRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    validateSearch: sanitizeSearch,
    path: '/',
    component: () => (
      <ProtectedRouteGuard unauthTarget={unauthTarget}>
        <HomePage />
      </ProtectedRouteGuard>
    ),
  });

  // Any other path, once signed in: the 404 page inside the shell (menu and top bar stay, so the user is not lost).
  // Signed out, the guard sends to the login page first, as for every shell route. This catch-all takes every
  // unknown path, so the root route needs no notFoundComponent (nothing throws notFound()).
  const notFoundRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    path: '$',
    component: function ShellNotFound() {
      const navigate = useNavigate();
      return (
        <ProtectedRouteGuard unauthTarget={unauthTarget}>
          <NotFoundPage onGoHome={() => void navigate({ to: '/' })} />
        </ProtectedRouteGuard>
      );
    },
  });

  // Keep old bookmarks working while dashboards live on Home.
  const reportsRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    path: '/reports',
    beforeLoad: () => {
      throw redirect({ to: '/' });
    },
  });

  const inboxRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    validateSearch: sanitizeSearch,
    path: '/inbox',
    component: () => (
      <ProtectedRouteGuard unauthTarget={unauthTarget}>
        <InboxPage />
      </ProtectedRouteGuard>
    ),
  });

  const settingsRoutes = (
    ['profile', 'security', 'appearance', 'notifications', 'filters', 'tokens'] as const
  ).map((section) =>
    createRoute({
      getParentRoute: () => shellLayoutRoute,
    validateSearch: sanitizeSearch,
      path: `/settings/${section}`,
      component: () => (
        <ProtectedRouteGuard bundle="settings" unauthTarget={unauthTarget}>
          <PersonalSettingsPage section={section} />
        </ProtectedRouteGuard>
      ),
    }),
  );
  const settingsIndexRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    path: '/settings',
    beforeLoad: () => {
      throw redirect({ to: '/settings/profile' });
    },
  });

  const adminIamRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    validateSearch: sanitizeSearch,
    path: '/admin/iam',
    component: () => (
      <ProtectedRouteGuard anyPermission={ADMIN_ACCESS.iam} bundle="admin" unauthTarget={unauthTarget}>
        <AdminIamPage />
      </ProtectedRouteGuard>
    ),
  });
  const adminRbacRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    validateSearch: sanitizeSearch,
    path: '/admin/rbac',
    component: () => (
      <ProtectedRouteGuard anyPermission={ADMIN_ACCESS.rbac} bundle="admin" unauthTarget={unauthTarget}>
        <AdminRbacPage />
      </ProtectedRouteGuard>
    ),
  });
  const adminSecurityRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    validateSearch: sanitizeSearch,
    path: '/admin/security',
    component: () => (
      <ProtectedRouteGuard anyPermission={ADMIN_ACCESS.security} bundle="admin" unauthTarget={unauthTarget}>
        <AdminSecurityPage />
      </ProtectedRouteGuard>
    ),
  });
  const adminSystemRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    validateSearch: sanitizeSearch,
    path: '/admin/system',
    component: () => (
      <ProtectedRouteGuard anyPermission={ADMIN_ACCESS.system} bundle="admin" unauthTarget={unauthTarget}>
        <AdminSystemPage />
      </ProtectedRouteGuard>
    ),
  });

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
            onError={(err) => reportUncaught(api, err, { appVersion, pathname: router.state.location.pathname })}
            crash={PluginCrashPage}
          />
        </PluginI18nGate>
      </LazyPage>
    );
  }

  // Module/plugin routes: plugin tắt vẫn đăng ký route (để báo "đang tắt" thay vì 404), lọc ở ModulePage.
  const moduleRoutes = [
    ...options.modules.map((mod) => [mod, false] as const),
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

  const routeTree = rootRoute.addChildren([
    loginRoute,
    mfaRoute,
    enrollRoute,
    linkRoute,
    forgotRoute,
    resetRoute,
    inviteRoute,
    reactivateRoute,
    emailRoute,
    sessionExpiredRoute,
    shellLayoutRoute.addChildren([
      homeRoute,
      reportsRoute,
      inboxRoute,
      settingsIndexRoute,
      ...settingsRoutes,
      adminIamRoute,
      adminRbacRoute,
      adminSecurityRoute,
      adminSystemRoute,
      ...moduleRoutes,
      notFoundRoute,
    ]),
  ]);

  const router = createRouter({
    routeTree,
    defaultErrorComponent: RouteError,
    history: options.history ?? (typeof window !== 'undefined' ? createBrowserHistory() : undefined),
  });

  // Wire global UI-08 error hooks on API client
  api.setHooks({
    getLocale: () => i18n.language || 'vi',
    onUnauthenticated: () => {
      const loc = router.state.location;
      if (!loc.pathname.startsWith('/login') && !loc.pathname.startsWith('/session-expired')) {
        void router.navigate({
          to: unauthTarget(),
          search: { return_to: `${loc.pathname}${loc.searchStr ?? ''}` } as any,
        });
        // Bỏ trạng thái phiên cũ: nếu giữ 'active' thì bấm Back sẽ mở lại trang và bắn một loạt 401 nữa. Chỉ làm khi
        // đang ở trong app: 401 về muộn lúc người kế tiếp đang đăng nhập không được xoá phiên dở của họ.
        clearAuthRef.current?.();
      }
    },
    onReauthRequired: () =>
      new Promise<boolean>((resolve) => {
        if (!setOverlayState) {
          resolve(false);
          return;
        }
        setOverlayState((prev) => ({ ...prev, reauthResolvers: pushResolver(prev.reauthResolvers, resolve) }));
      }),
    onPrivacyNoticeRequired: async () => {
      if (!setOverlayState) return false;
      try {
        let notice = activePrivacyNotice;
        if (!notice) {
          if (!privacyFetch) {
            privacyFetch = api
              .GET('/privacy-notice', { skipErrorHooks: true })
              .then((n) => {
                activePrivacyNotice = n;
                return n;
              })
              .finally(() => {
                privacyFetch = null;
              });
          }
          notice = await privacyFetch;
        }
        const resolvedNotice = notice;
        return await new Promise<boolean>((resolve) => {
          if (!setOverlayState) {
            resolve(false);
            return;
          }
          setOverlayState((prev) => ({
            ...prev,
            privacyNotice: prev.privacyNotice ?? resolvedNotice,
            privacyResolvers: pushResolver(prev.privacyResolvers, resolve),
          }));
        });
      } catch {
        return false;
      }
    },
    onRateLimitWait: (seconds) => rateWaitSink.current?.(seconds),
    onRateLimited: (_err, seconds) => {
      if (rateLimitTimer !== null) clearTimeout(rateLimitTimer);
      setOverlayState?.((prev) => ({ ...prev, rateLimitSeconds: seconds }));
      rateLimitTimer = setTimeout(() => {
        rateLimitTimer = null;
        setOverlayState?.((prev) => ({ ...prev, rateLimitSeconds: null }));
      }, Math.min(seconds, 60) * 1000);
    },
    onMaintenance: (err) => {
      setOverlayState?.((prev) => ({
        ...prev,
        maintenanceMessage: err.problem.detail || err.problem.title || '',
      }));
    },
  });

  type ServerBrand = { name?: string; logo?: string; primary?: string };

  function safeLogoUrl(raw: string | undefined): string | undefined {
    if (!raw) return undefined;
    const s = raw.trim();
    if (s.startsWith('/') && !s.startsWith('//')) return s;
    if (/^data:image\/(?:png|jpeg|webp|gif|svg\+xml);base64,[A-Za-z0-9+/=]+$/i.test(s)) return s;
    return /^https?:\/\//i.test(s) ? s : undefined;
  }

  function mergeBrand(base: BrandConfig, server?: ServerBrand | null): BrandConfig {
    if (!server) return base;
    const name = server.name?.trim() || base.name;
    const logo = server.logo === '' ? undefined : (safeLogoUrl(server.logo) ?? base.logo);
    const cand = server.primary?.trim();
    let primaryColor = cand === '' ? undefined : base.primaryColor;
    let primaryForegroundColor = cand === '' ? undefined : base.primaryForegroundColor;
    if (cand && isHexColor(cand)) {
      const fg = base.primaryForegroundColor ?? '#ffffff';
      if (meetsWCAGAA(fg, cand)) {
        primaryColor = cand;
        primaryForegroundColor = fg;
      }
    }
    return { ...base, name, logo, primaryColor, primaryForegroundColor };
  }

  function RuntimeThemeProvider({ baseBrand, children }: { baseBrand: BrandConfig; children: React.ReactNode }) {
    const { meta } = useAuth();
    // Đọc cache từ GET /auth/sso/providers khi ở trang công khai (không tự phát request thừa khi đã có phiên).
    const publicSignIn = useQuery<{ brand?: ServerBrand }>({
      queryKey: ['auth', 'sign-in-config'],
      enabled: false,
      queryFn: () => Promise.resolve({}),
    });
    const serverBrand = meta?.brand ?? publicSignIn.data?.brand;
    const effectiveBrand = useMemo(() => mergeBrand(baseBrand, serverBrand), [baseBrand, serverBrand]);
    useEffect(() => {
      if (typeof document !== 'undefined' && effectiveBrand.name) {
        document.title = effectiveBrand.name;
      }
    }, [effectiveBrand.name]);
    return <ThemeProvider brand={effectiveBrand}>{children}</ThemeProvider>;
  }

  // Core strings of a language other than Vietnamese load on demand (webkit-core i18n): show the loading state
  // until they are in, so a user who chose English never sees a Vietnamese flash.
  function CoreLocaleGate({ children }: { children: React.ReactNode }) {
    const { ready } = useTranslation('core');
    return ready ? <>{children}</> : <AppLoadingFallback />;
  }

  function App() {
    return (
      <I18nextProvider i18n={i18n}>
       <CoreLocaleGate>
        <QueryClientProvider client={queryClient}>
          <AuthProvider
            api={api}
            initialSession={options.initialAuth?.session ?? null}
            initialUser={options.initialAuth?.user ?? null}
            initialMeta={options.initialAuth?.meta ?? null}
            initialPreferences={options.initialAuth?.preferences ?? null}
            skipInitialFetch={options.initialAuth?.skipInitialFetch ?? false}
            clearAuthRef={clearAuthRef}
            onLogout={() => {
              sessionWasActive = false;
            }}
            onSessionClear={() => {
              void queryClient.cancelQueries();
              queryClient.clear();
              pluginQuery.clear();
            }}
          >
            <RuntimeThemeProvider baseBrand={options.brand}>
              <PermissionProvider
                initialPermissions={options.initialAuth?.permissions}
                skipInitialFetch={options.initialAuth?.skipInitialFetch ?? false}
              >
                <PluginRuntimeContext.Provider value={pluginRuntime}>
                <PluginScopeContext.Provider value={pluginQuery.scope}>
                  <ActiveSlotProvider>
                    <ToastProvider>
                      <MutationErrorToasts sink={errorSink} waitSink={rateWaitSink} />
                      <PreferencesSync />
                      <RouterProvider router={router} />
                    </ToastProvider>
                  </ActiveSlotProvider>
                </PluginScopeContext.Provider>
                </PluginRuntimeContext.Provider>
              </PermissionProvider>
            </RuntimeThemeProvider>
          </AuthProvider>
        </QueryClientProvider>
       </CoreLocaleGate>
      </I18nextProvider>
    );
  }

  function mount(selector: string | HTMLElement) {
    const el =
      typeof selector === 'string' ? document.querySelector<HTMLElement>(selector) : selector;
    if (!el) {
      throw new Error(`Mount target "${String(selector)}" not found`);
    }
    const root = createRoot(el);
    root.render(
      <React.StrictMode>
        <App />
      </React.StrictMode>,
    );
    return root;
  }

  return { App, router, api, i18n, queryClient, mount };
}
