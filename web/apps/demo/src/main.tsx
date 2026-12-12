import './index.css';
import { createApp } from '@hieunyit/webkit-app';
import { loadPlugins } from '@hieunyit/webkit-core';
import showcase from './modules/showcase';
import { plugins } from './plugins_gen';

// Plugins (plugins/*, e.g. inventory) are lazy chunks listed in plugins_gen.ts (`webkit-plugin sync`): loaded in
// parallel before mounting, then mounted only while enabled (GET /meta enabled_plugins). `modules` are always on.
void loadPlugins(plugins).then((loaded) =>
  createApp({
    modules: [showcase],
    plugins: loaded,
    brand: {
      name: 'FCI Inventory',
      primaryColor: '#1d4ed8',
      primaryForegroundColor: '#ffffff',
    },
  }).mount('#root'),
);
