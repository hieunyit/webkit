import React, { createContext, useContext, useEffect, useMemo, useState } from 'react';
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

/** i18n của một plugin đang bật (bắt đầu nạp ở lần hỏi đầu tiên); undefined = plugin không có i18n. */
function pluginI18n({ i18n }: PluginRuntime, p: WebkitModule): ModuleI18nResource | undefined {
  if (!i18n || !p.i18n) return undefined;
  let r = i18n.loaded.get(p.id);
  if (!r) i18n.loaded.set(p.id, (r = createModuleI18nResource(i18n.instance, [p])));
  return r;
}

function isReady(r: ModuleI18nResource | undefined): boolean {
  try {
    r?.read();
    return true;
  } catch {
    return false;
  }
}

/**
 * Module đang hoạt động: module thường + plugin đang bật ĐÃ nạp xong i18n. Dùng cho nav, slot, tìm kiếm. Plugin chỉ
 * xuất hiện khi chuỗi đã có (không nháy key thô); shell đang hiện không bị che đi để chờ plugin.
 */
export function useActiveModules(): WebkitModule[] {
  const runtime = useContext(PluginRuntimeContext);
  const { modules, plugins } = runtime;
  const enabled = useEnabledPlugins();
  const [loads, setLoads] = useState(0);
  useEffect(() => {
    let live = true;
    const waiting = plugins.filter((p) => isPluginEnabled(enabled, p.id)).map((p) => pluginI18n(runtime, p)).filter((r) => !isReady(r));
    if (waiting.length) void Promise.all(waiting.map((r) => r!.promise)).then(() => live && setLoads((n) => n + 1));
    return () => {
      live = false;
    };
  }, [runtime, plugins, enabled]);
  return useMemo(
    () => (plugins.length ? [...modules, ...plugins.filter((p) => isPluginEnabled(enabled, p.id) && isReady(pluginI18n(runtime, p)))] : modules),
    // eslint-disable-next-line react-hooks/exhaustive-deps -- loads: recompute once a plugin's i18n has finished loading
    [runtime, modules, plugins, enabled, loads],
  );
}

/** Suspense tới khi i18n của plugin đã nạp: bọc riêng trang của plugin đó, không bọc shell. */
export function PluginI18nGate({ pluginId, children }: { pluginId: string; children: React.ReactNode }) {
  const runtime = useContext(PluginRuntimeContext);
  const p = runtime.plugins.find((m) => m.id === pluginId);
  if (p) pluginI18n(runtime, p)?.read();
  return <>{children}</>;
}
