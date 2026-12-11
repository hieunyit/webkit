import { defineModule } from '@hieuny/webkit-core';

export default defineModule({
  id: 'inventory',
  routes: [
    {
      path: '/resources',
      page: () => import('./pages/ResourceList'),
      permission: 'resource:read',
      title: 'nav.resources',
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
        permission: 'resource:read',
        order: 10,
      },
    ],
  },
  i18n: {
    vi: () => import('./i18n/vi.json'),
    en: () => import('./i18n/en.json'),
  },
});
