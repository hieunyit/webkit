// Frontend of the inventory plugin (plugins/inventory). The app gets it from plugins_gen.ts (`webkit-plugin sync`):
// createApp({ plugins }) mounts it only while the plugin is enabled (GET /meta enabled_plugins).
import { defineModule } from '@hieunyit/webkit-core';
import { ResourceSearchResult } from './slots/searchResult';
import { deleteArchivedResources } from './bulk';

export default defineModule({
  id: 'inventory',
  routes: [
    {
      path: '/resources',
      title: 'nav.resources',
      page: () => import('./pages/ResourceList'),
      permission: 'resource:read',
    },
    {
      path: '/resources/$resourceId',
      title: 'resources.detail',
      page: () => import('./pages/ResourceDetail'),
      permission: 'resource:read',
    },
  ],
  nav: [
    {
      section: 'main',
      label: 'nav.resources',
      icon: 'server',
      to: '/resources',
      permission: 'resource:read',
      order: 20,
    },
  ],
  slots: {
    'home.widgets': [
      {
        id: 'resources-summary',
        component: () => import('./slots/ResourcesSummary'),
      },
    ],
    'list.bulkActions': [deleteArchivedResources],
  },
  contextSwitcher: () => import('./slots/CustomerSwitcher'),
  search: { renderResult: ResourceSearchResult },
  i18n: {
    vi: () => import('./i18n/vi.json'),
    en: () => import('./i18n/en.json'),
  },
});
