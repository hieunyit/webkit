import { useContext, useMemo } from 'react';
import type { WebkitModule } from '@hieunyit/webkit-core';
import { PluginRuntimeContext, isPluginEnabled, useEnabledPlugins } from './plugins';

/** Toàn bộ module + plugin đã biên dịch, kèm cờ plugin/đang bật (trang quản trị: cây quyền, xem trước menu). */
export function useAppModules(): Array<{ module: WebkitModule; plugin: boolean; enabled: boolean }> {
  const { modules, plugins } = useContext(PluginRuntimeContext);
  const enabled = useEnabledPlugins();
  return useMemo(
    () => [
      ...modules.map((module) => ({ module, plugin: false, enabled: true })),
      ...plugins.map((module) => ({ module, plugin: true, enabled: isPluginEnabled(enabled, module.id) === true })),
    ],
    [modules, plugins, enabled],
  );
}

