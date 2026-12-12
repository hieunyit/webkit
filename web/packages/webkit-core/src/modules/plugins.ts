import type { WebkitModule } from './types';

/** A plugin frontend as `plugins_gen.ts` lists it: a lazy chunk (`() => import('@webkit-plugin/<id>')`). */
export type PluginLoader = () => Promise<{ default: WebkitModule }>;

/**
 * Loads the plugin chunks of `plugins_gen.ts` in parallel, before `createApp`. Plugins are lazy chunks so that adding
 * one does not grow the initial bundle. A chunk that fails to load is left out (logged): the app still starts, the
 * plugin's routes show 404 until the next reload.
 */
export async function loadPlugins(loaders: readonly PluginLoader[]): Promise<WebkitModule[]> {
  const settled = await Promise.allSettled(loaders.map((load) => load()));
  const out: WebkitModule[] = [];
  settled.forEach((r) => {
    if (r.status === 'fulfilled') out.push(r.value.default);
    else console.error('webkit: plugin chunk failed to load', r.reason);
  });
  return out;
}
