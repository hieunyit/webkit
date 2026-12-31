import '../src/index.css';
import { createApp } from '@hieunyit/webkit-app';
import { loadPlugins, type PluginLoader } from '@hieunyit/webkit-core';
import showcase from '../src/modules/showcase';

const plugins: PluginLoader[] = [
  () => import('@webkit-plugin/inventory'),
  () => import('virtual:startup-two'),
  () => import('virtual:startup-three'),
  () => import('virtual:startup-four'),
  () => import('virtual:startup-five'),
];

const options = new URLSearchParams(location.search);
const loaders = plugins.slice(0, Number(options.get('plugins'))).map((load) => async () => {
  const plugin = await load();
  performance.mark('plugin-loaded', { detail: plugin.default.id });
  return plugin;
});

void loadPlugins(loaders).then(async (loaded) => {
  if (options.has('extra')) {
    const { default: payload } = await import('virtual:startup-extra');
    performance.mark('extra-loaded', { detail: payload.length });
  }
  const app = createApp({
    modules: [showcase],
    plugins: loaded,
    brand: {
      name: 'Webkit',
      logo: '/brand/logo.svg',
      primaryColor: '#2563eb',
      primaryForegroundColor: '#ffffff',
    },
    initialAuth: { user: null, skipInitialFetch: true },
  });

  performance.mark('mount', { detail: loaded.map((plugin) => plugin.id) });
  app.mount('#root');
  performance.mark('mounted');
});
