import React, { useEffect } from 'react';
import { QueryClientProvider, type QueryClient } from '@tanstack/react-query';
import { RouterProvider, type AnyRouter } from '@tanstack/react-router';
import { I18nextProvider, useTranslation } from 'react-i18next';
import {
  AuthProvider,
  PermissionProvider,
  PluginScopeContext,
  PreferencesSync,
  SlotProvider,
  type BrandConfig,
  type createWebkitI18n,
  type WebkitApiClient,
} from '@hieunyit/webkit-core';
import { ToastProvider, useToast } from '@hieunyit/webkit-ui';
import type { CreateAppOptions } from '../createApp';
import type { ErrorSink } from '../lib/mutationErrors';
import { PluginRuntimeContext, useActiveModules, type PluginRuntime } from '../shell/plugins';
import type { createPluginQueryScope } from '../shell/pluginQuery';
import { RuntimeThemeProvider } from './brand';
import { AppLoadingFallback } from './LazyPage';
import type { SessionState } from './sessionState';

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

/** Slot chỉ gồm module đang hoạt động (plugin tắt thì widget của nó biến mất ngay khi /meta đổi). */
function ActiveSlotProvider({ children }: { children: React.ReactNode }) {
  return <SlotProvider modules={useActiveModules()}>{children}</SlotProvider>;
}

// Core strings of a language other than Vietnamese load on demand (webkit-core i18n): show the loading state
// until they are in, so a user who chose English never sees a Vietnamese flash.
function CoreLocaleGate({ children }: { children: React.ReactNode }) {
  const { ready } = useTranslation('core');
  return ready ? <>{children}</> : <AppLoadingFallback />;
}

/** The provider stack around the router, bound to one app instance. */
export function createAppComponent({
  api,
  i18n,
  router,
  brand,
  initialAuth,
  queryClient,
  pluginQuery,
  pluginRuntime,
  session,
  errorSink,
  rateWaitSink,
}: {
  api: WebkitApiClient;
  i18n: ReturnType<typeof createWebkitI18n>;
  router: AnyRouter;
  brand: BrandConfig;
  initialAuth: CreateAppOptions['initialAuth'];
  queryClient: QueryClient;
  pluginQuery: ReturnType<typeof createPluginQueryScope>;
  pluginRuntime: PluginRuntime;
  session: SessionState;
  errorSink: ErrorSink;
  rateWaitSink: { current: ((seconds: number) => void) | null };
}) {
  function App() {
    return (
      <I18nextProvider i18n={i18n}>
       <CoreLocaleGate>
        <QueryClientProvider client={queryClient}>
          <AuthProvider
            api={api}
            initialSession={initialAuth?.session ?? null}
            initialUser={initialAuth?.user ?? null}
            initialMeta={initialAuth?.meta ?? null}
            initialPreferences={initialAuth?.preferences ?? null}
            skipInitialFetch={initialAuth?.skipInitialFetch ?? false}
            clearAuthRef={session.clearAuthRef}
            onLogout={() => {
              session.sessionWasActive = false;
            }}
            onSessionClear={() => {
              void queryClient.cancelQueries();
              queryClient.clear();
              pluginQuery.clear();
            }}
          >
            <RuntimeThemeProvider baseBrand={brand}>
              <PermissionProvider
                initialPermissions={initialAuth?.permissions}
                skipInitialFetch={initialAuth?.skipInitialFetch ?? false}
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

  return App;
}
