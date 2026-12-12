import React, { createContext, useContext, useMemo } from 'react';
import { createModuleI18nResource, useAuth, type ModuleI18nResource, type WebkitModule } from '@hieunyit/webkit-core';

/**
 * Plugin đang bật theo `/meta.enabled_plugins`: `null` = chưa biết (đang tải /meta: route plugin chờ, menu/slot chưa
 * hiện plugin); `true` = server cũ không có field → mọi plugin coi như bật (plugin-contract §6); mảng = đúng các id bật.
 */
type EnabledPlugins = readonly string[] | true | null;

export const isPluginEnabled = (enabled: EnabledPlugins, id: string): boolean | undefined =>
  enabled === null ? undefined : enabled === true || enabled.includes(id);

export interface PluginRuntime {
  /** Module luôn bật (không phải plugin). */
  modules: WebkitModule[];
  /** Mọi plugin đã biên dịch (kể cả đang tắt). */
  plugins: WebkitModule[];
  /** Không tải /meta lúc khởi động (SSR/test): meta null nghĩa là mọi plugin bật. */
  assumeAll?: boolean;
  /** i18n từng plugin: chỉ nạp khi plugin đang bật, một lần cho mỗi id. */
  i18n?: { instance: Parameters<typeof createModuleI18nResource>[0]; loaded: Map<string, ModuleI18nResource> };
}

export const PluginRuntimeContext = createContext<PluginRuntime>({ modules: [], plugins: [], assumeAll: true });

/** Trạng thái bật của plugin theo /meta hiện tại. */
export function useEnabledPlugins(): EnabledPlugins {
  const meta = useAuth().meta as { enabled_plugins?: string[] } | null;
  const { assumeAll } = useContext(PluginRuntimeContext);
  return meta ? (meta.enabled_plugins ?? true) : assumeAll ? true : null;
}

/** Module đang hoạt động: module thường + plugin đang bật. Dùng cho nav, slot, tìm kiếm. */
export function useActiveModules(): WebkitModule[] {
  const { modules, plugins } = useContext(PluginRuntimeContext);
  const enabled = useEnabledPlugins();
  return useMemo(
    () => (plugins.length ? [...modules, ...plugins.filter((p) => isPluginEnabled(enabled, p.id))] : modules),
    [modules, plugins, enabled],
  );
}

/** Suspense tới khi i18n của mọi plugin đang bật đã nạp (không nháy key thô khi vừa bật plugin). */
export function PluginI18nGate({ children }: { children: React.ReactNode }) {
  const { plugins, i18n } = useContext(PluginRuntimeContext);
  const enabled = useEnabledPlugins();
  for (const p of plugins) {
    if (!i18n || !p.i18n || !isPluginEnabled(enabled, p.id)) continue;
    let r = i18n.loaded.get(p.id);
    if (!r) i18n.loaded.set(p.id, (r = createModuleI18nResource(i18n.instance, [p])));
    r.read();
  }
  return <>{children}</>;
}
