import React from 'react';
import { createRoot } from 'react-dom/client';
import type { QueryClient } from '@tanstack/react-query';
import { type RouterHistory } from '@tanstack/react-router';
import {
  createApiClient,
  createWebkitI18n,
  createModuleI18nResource,
  validateModules,
  type MetaSeed,
  type PreferencesSeed,
  type BrandConfig,
  type SessionSeed,
  type SupportedLocale,
  type UserSeed,
  type WebkitApiClient,
  type WebkitModule,
} from '@hieunyit/webkit-core';
import { installApiHooks } from './app/apiHooks';
import { createAppComponent } from './app/providers';
import { createQueryClientFactory } from './app/queryClientFactory';
import { createAppRouter } from './app/router';
import { createSessionState } from './app/sessionState';
import type { ErrorSink } from './lib/mutationErrors';
import type { PluginRuntime } from './shell/plugins';
import { createPluginQueryScope } from './shell/pluginQuery';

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

export function createApp(options: CreateAppOptions) {
  const plugins = options.plugins ?? [];
  validateModules([...options.modules, ...plugins]);

  const api = options.apiClient ?? createApiClient({ baseUrl: options.apiBaseUrl ?? '/api/v1' });
  const i18n = createWebkitI18n(options.defaultLocale ?? 'vi');
  // zod chỉ cần khi có form: nạp lười để khỏi nằm trong bundle ban đầu.
  void import('./i18n/zodVi').then((m) => m.installZodErrorMap(() => i18n.language || 'vi'));
  const errorSink: ErrorSink = { current: null };
  const rateWaitSink: { current: ((seconds: number) => void) | null } = { current: null };
  const createQueryClient = createQueryClientFactory(i18n, errorSink);
  const queryClient: QueryClient = createQueryClient();
  const pluginQuery = createPluginQueryScope(plugins.map((p) => p.id), createQueryClient);

  // X7: module i18n starts loading now; the shell renders behind <ModuleI18nGate> (Suspense) so no raw keys flash.
  const moduleI18n = createModuleI18nResource(i18n, options.modules);

  const pluginRuntime: PluginRuntime = {
    modules: options.modules,
    plugins,
    assumeAll: options.initialAuth?.skipInitialFetch,
    i18n: { instance: i18n, loaded: new Map() },
  };

  const appVersion = options.appVersion ?? 'dev';
  const session = createSessionState();
  const router = createAppRouter({
    api,
    appVersion,
    history: options.history,
    modules: options.modules,
    plugins,
    moduleI18n,
    session,
  });

  installApiHooks({ api, i18n, router, session, rateWaitSink });

  const App = createAppComponent({
    api,
    i18n,
    router,
    brand: options.brand,
    initialAuth: options.initialAuth,
    queryClient,
    pluginQuery,
    pluginRuntime,
    session,
    errorSink,
    rateWaitSink,
  });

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
