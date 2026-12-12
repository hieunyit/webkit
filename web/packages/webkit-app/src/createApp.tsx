import React, { lazy, Suspense, useEffect, useRef, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import {
  Outlet,
  RouterProvider,
  createBrowserHistory,
  createRootRoute,
  createRoute,
  createRouter,
  useNavigate,
  type RouterHistory,
} from '@tanstack/react-router';
import { I18nextProvider, useTranslation } from 'react-i18next';
import {
  AuthProvider,
  PreferencesSync,
  PermissionProvider,
  PluginSurface,
  SlotProvider,
  ThemeProvider,
  createApiClient,
  createWebkitI18n,
  createModuleI18nResource,
  type ModuleI18nResource,
  useAuth,
  useHasAnyPermission,
  usePermission,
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
import { LoadingState, NavigationGuardContext, ToastProvider, useToast } from '@hieunyit/webkit-ui';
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
    <Suspense fallback={<LoadingState rows={4} />}>
      {bundle ? <RequireBundle name={bundle}>{children}</RequireBundle> : children}
    </Suspense>
  );
}

function ProtectedRouteGuard({
  permission,
  anyPermission,
  bundle,
  children,
}: {
  permission?: string;
  /** Có BẤT KỲ quyền nào trong danh sách là vào được (dùng chung danh sách với sidebar). */
  anyPermission?: readonly string[];
  bundle?: LazyBundleName;
  children: React.ReactNode;
}) {
  const { status, scope } = useAuth();
  const single = usePermission(permission, scope);
  const anyAllowed = useHasAnyPermission(anyPermission ? [...anyPermission] : [], scope);
  const allowed = anyPermission ? anyAllowed : single.allowed;
  const isLoading = single.isLoading;
  const navigate = useNavigate();

  useEffect(() => {
    if (status === 'unauthenticated') {
      const currentPath =
        typeof window !== 'undefined'
          ? `${window.location.pathname}${window.location.search}`
          : '/';
      void navigate({
        to: '/login',
        search: { return_to: currentPath } as any,
      });
    } else if (status === 'pending_mfa') {
      void navigate({ to: '/login/mfa' });
    } else if (status === 'mfa_enrollment_required') {
      void navigate({ to: '/login/enroll' });
    } else if (status === 'pending_link') {
      void navigate({ to: '/login/link' });
    }
  }, [status, navigate]);

  if (status === 'loading' || (status === 'active' && isLoading && (permission || anyPermission))) {
    return <LoadingState rows={4} />;
  }

  if (status !== 'active') {
    return <LoadingState rows={2} />;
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
  const queryClient = new QueryClient({
    mutationCache: createMutationCache(errorSink, {
      conflictMessage: () => i18n.t('errors.conflict412Toast', { ns: 'core' }),
      translate: (key, opts) => String(i18n.t(key, { ns: 'core', ...opts } as never)),
    }),
    defaultOptions: {
      queries: {
        retry: false,
        refetchOnWindowFocus: false,
      },
    },
  });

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
    const error = rawError instanceof Error ? rawError : new Error(String(rawError));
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
    notFoundComponent: () => {
      const navigate = useNavigate();
      return <NotFoundPage onGoHome={() => void navigate({ to: '/' })} />;
    },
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

      useEffect(() => {
        setOverlayState = (updater) => overlaySetterRef.current(updater);
        return () => {
          setOverlayState = null;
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
          setOverlay((prev) => ({ ...prev, privacyNotice: null, privacyResolvers: settleAll(prev.privacyResolvers, true) }));
        },
        rateLimitSeconds: overlay.rateLimitSeconds,
      };

      return (
        <Suspense fallback={<LoadingState rows={4} />}>
          <ModuleI18nGate resource={moduleI18n}>
            <PluginI18nGate>
              <AppShell modules={activeModules} overlays={overlays}>
                <Outlet />
              </AppShell>
            </PluginI18nGate>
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
      <ProtectedRouteGuard>
        <HomePage />
      </ProtectedRouteGuard>
    ),
  });

  const inboxRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    validateSearch: sanitizeSearch,
    path: '/inbox',
    component: () => (
      <ProtectedRouteGuard>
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
        <ProtectedRouteGuard bundle="settings">
          <PersonalSettingsPage section={section} />
        </ProtectedRouteGuard>
      ),
    }),
  );

  const adminIamRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    validateSearch: sanitizeSearch,
    path: '/admin/iam',
    component: () => (
      <ProtectedRouteGuard anyPermission={ADMIN_ACCESS.iam} bundle="admin">
        <AdminIamPage />
      </ProtectedRouteGuard>
    ),
  });
  const adminRbacRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    validateSearch: sanitizeSearch,
    path: '/admin/rbac',
    component: () => (
      <ProtectedRouteGuard anyPermission={ADMIN_ACCESS.rbac} bundle="admin">
        <AdminRbacPage />
      </ProtectedRouteGuard>
    ),
  });
  const adminSecurityRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    validateSearch: sanitizeSearch,
    path: '/admin/security',
    component: () => (
      <ProtectedRouteGuard anyPermission={ADMIN_ACCESS.security} bundle="admin">
        <AdminSecurityPage />
      </ProtectedRouteGuard>
    ),
  });
  const adminSystemRoute = createRoute({
    getParentRoute: () => shellLayoutRoute,
    validateSearch: sanitizeSearch,
    path: '/admin/system',
    component: () => (
      <ProtectedRouteGuard anyPermission={ADMIN_ACCESS.system} bundle="admin">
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
          {enabled === undefined ? <LoadingState rows={4} /> : <PluginDisabledPage plugin={moduleId} />}
        </LazyPage>
      );
    return (
      <PluginSurface
        pluginId={moduleId}
        loader={loader}
        fallback={<LoadingState rows={4} />}
        onError={(err) => reportUncaught(api, err, { appVersion, pathname: router.state.location.pathname })}
        crash={PluginCrashPage}
      />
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
        component: () => (
          <ProtectedRouteGuard permission={routeDef.public ? undefined : routeDef.permission}>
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
      inboxRoute,
      ...settingsRoutes,
      adminIamRoute,
      adminRbacRoute,
      adminSecurityRoute,
      adminSystemRoute,
      ...moduleRoutes,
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
          to: sessionWasActive ? '/session-expired' : '/login',
          search: { return_to: `${loc.pathname}${loc.searchStr ?? ''}` } as any,
        });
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
        const notice = await api.GET('/privacy-notice', { skipErrorHooks: true });
        return await new Promise<boolean>((resolve) => {
          setOverlayState?.((prev) => ({
            ...prev,
            privacyNotice: notice,
            privacyResolvers: pushResolver(prev.privacyResolvers, resolve),
          }));
        });
      } catch {
        return false;
      }
    },
    onRateLimitWait: (seconds) => rateWaitSink.current?.(seconds),
    onRateLimited: (_err, seconds) => {
      setOverlayState?.((prev) => ({ ...prev, rateLimitSeconds: seconds }));
      setTimeout(() => {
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

  function App() {
    return (
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={queryClient}>
          <ThemeProvider brand={options.brand}>
            <AuthProvider
              api={api}
              initialSession={options.initialAuth?.session ?? null}
              initialUser={options.initialAuth?.user ?? null}
              initialMeta={options.initialAuth?.meta ?? null}
              initialPreferences={options.initialAuth?.preferences ?? null}
              skipInitialFetch={options.initialAuth?.skipInitialFetch ?? false}
            >
              <PermissionProvider
                initialPermissions={options.initialAuth?.permissions}
                skipInitialFetch={options.initialAuth?.skipInitialFetch ?? false}
              >
                <PluginRuntimeContext.Provider value={pluginRuntime}>
                  <ActiveSlotProvider>
                    <ToastProvider>
                      <MutationErrorToasts sink={errorSink} waitSink={rateWaitSink} />
                      <PreferencesSync />
                      <RouterProvider router={router} />
                    </ToastProvider>
                  </ActiveSlotProvider>
                </PluginRuntimeContext.Provider>
              </PermissionProvider>
            </AuthProvider>
          </ThemeProvider>
        </QueryClientProvider>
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
