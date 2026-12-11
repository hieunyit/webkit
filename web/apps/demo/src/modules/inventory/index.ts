import { defineModule } from '@hieuny/webkit-core';
import { ResourceSearchItem } from './slots/ResourceSearchItem';

export default defineModule({
  id: 'inventory',
  routes: [
    {
      path: '/resources',
      page: () => import('./pages/ResourceList'),
      permission: 'resource:read',
    },
    {
      path: '/showcase',
      page: () => import('./pages/Showcase'),
      public: true,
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
  },
  contextSwitcher: () => import('./slots/CustomerSwitcher'),
  search: { renderResult: ResourceSearchItem },
  i18n: {
    vi: () => import('./i18n/vi.json'),
    en: () => import('./i18n/en.json'),
  },
});
